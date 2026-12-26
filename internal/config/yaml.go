package config

import (
	"bufio"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

func stripComment(line string) string {
	var inSingle, inDouble bool
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '\'':
			if !inDouble {
				inSingle = !inSingle
			}
		case '"':
			if !inSingle && (i == 0 || line[i-1] != '\\') {
				inDouble = !inDouble
			}
		case '#':
			if !inSingle && !inDouble && (i == 0 || line[i-1] == ' ' || line[i-1] == '\t') {
				return line[:i]
			}
		}
	}
	return line
}

func unquote(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')) {
		return s[1 : len(s)-1]
	}
	return s
}

func splitKV(s string) (string, string, bool) {
	idx := strings.IndexByte(s, ':')
	if idx <= 0 {
		return "", "", false
	}
	return strings.TrimSpace(s[:idx]), strings.TrimSpace(s[idx+1:]), true
}

func parseYAML(data []byte, cfg *Config) error {
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	section := ""
	lineNo := 0
	var inAllowFiles bool
	var protectItemIndent int
	for sc.Scan() {
		lineNo++
		raw := strings.TrimRight(stripComment(sc.Text()), " \t\r")
		if strings.TrimSpace(raw) == "" {
			continue
		}
		if strings.HasPrefix(raw, "\t") {
			return fmt.Errorf("line %d: tabs are not allowed in ratchet.yaml", lineNo)
		}
		indent := len(raw) - len(strings.TrimLeft(raw, " "))
		trimmed := strings.TrimSpace(raw)

		if indent == 0 {
			inAllowFiles = false
			protectItemIndent = 0
			k, v, ok := splitKV(trimmed)
			if !ok {
				return fmt.Errorf("line %d: expected key: value", lineNo)
			}
			section = k
			switch k {
			case "version":
				n, err := strconv.Atoi(unquote(v))
				if err != nil {
					return fmt.Errorf("line %d: invalid version %q", lineNo, v)
				}
				cfg.Version = n
			case "exclude", "caps", "slack", "window", "quality", "freeze", "forbid_imports", "protect", "waivers":
				if v != "" && v != "[]" && v != "{}" {
					return fmt.Errorf("line %d: unexpected inline value for %s", lineNo, k)
				}
			default:
				return fmt.Errorf("line %d: unknown top-level key %q", lineNo, k)
			}
			continue
		}

		switch section {
		case "exclude":
			if !strings.HasPrefix(trimmed, "- ") {
				return fmt.Errorf("line %d: expected '- <glob>' under exclude", lineNo)
			}
			cfg.Exclude = append(cfg.Exclude, unquote(strings.TrimPrefix(trimmed, "- ")))

		case "caps", "slack", "window":
			k, v, ok := splitKV(trimmed)
			if !ok {
				return fmt.Errorf("line %d: expected key: value under %s", lineNo, section)
			}
			if section == "window" && k == "since" {
				cfg.Window.Since = unquote(v)
				continue
			}
			n, err := strconv.Atoi(unquote(v))
			if err != nil || n < 0 {
				return fmt.Errorf("line %d: invalid integer %q for %s.%s", lineNo, v, section, k)
			}
			switch section {
			case "caps":
				err = setCap(&cfg.Caps, k, n)
			case "slack":
				err = setSlack(&cfg.Slack, k, n)
			case "window":
				err = setWindow(&cfg.Window, k, n)
			}
			if err != nil {
				return fmt.Errorf("line %d: %w", lineNo, err)
			}

		case "quality":
			if err := parseQualityLine(&cfg.Quality, trimmed, lineNo); err != nil {
				return err
			}
		case "freeze":
			if err := parseFreezeLine(&cfg.Freeze, trimmed, lineNo); err != nil {
				return err
			}
		case "forbid_imports":
			if err := parseImportLine(&cfg.ForbidImports, trimmed, lineNo); err != nil {
				return err
			}
		case "protect":
			if err := parseProtectLine(&cfg.Protect, trimmed, indent, &inAllowFiles, &protectItemIndent, lineNo); err != nil {
				return err
			}
		case "waivers":
			if err := parseWaiverLine(&cfg.Waivers, trimmed, lineNo); err != nil {
				return err
			}
		default:
			return errors.New("unexpected indentation outside section")
		}
	}
	return sc.Err()
}

func parseFreezeLine(list *[]FreezeRule, trimmed string, lineNo int) error {
	if strings.HasPrefix(trimmed, "- ") {
		item := strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))
		if k, v, ok := splitKV(item); ok {
			*list = append(*list, FreezeRule{})
			return setFreezeField(&(*list)[len(*list)-1], k, unquote(v), lineNo)
		}
		*list = append(*list, FreezeRule{Path: unquote(item)})
		return nil
	}
	if len(*list) == 0 {
		return fmt.Errorf("line %d: field before list item in freeze", lineNo)
	}
	k, v, ok := splitKV(trimmed)
	if !ok {
		return fmt.Errorf("line %d: expected key: value in freeze", lineNo)
	}
	return setFreezeField(&(*list)[len(*list)-1], k, unquote(v), lineNo)
}

func parseImportLine(list *[]ImportRule, trimmed string, lineNo int) error {
	if strings.HasPrefix(trimmed, "- ") {
		*list = append(*list, ImportRule{})
		item := strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))
		if item == "" {
			return nil
		}
		k, v, ok := splitKV(item)
		if !ok {
			return fmt.Errorf("line %d: expected key: value in forbid_imports", lineNo)
		}
		return setImportField(&(*list)[len(*list)-1], k, unquote(v), lineNo)
	}
	if len(*list) == 0 {
		return fmt.Errorf("line %d: field before list item in forbid_imports", lineNo)
	}
	k, v, ok := splitKV(trimmed)
	if !ok {
		return fmt.Errorf("line %d: expected key: value in forbid_imports", lineNo)
	}
	return setImportField(&(*list)[len(*list)-1], k, unquote(v), lineNo)
}

func parseWaiverLine(list *[]Waiver, trimmed string, lineNo int) error {
	if strings.HasPrefix(trimmed, "- ") {
		*list = append(*list, Waiver{})
		item := strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))
		if item == "" {
			return nil
		}
		k, v, ok := splitKV(item)
		if !ok {
			return fmt.Errorf("line %d: expected key: value in waivers", lineNo)
		}
		return setWaiverField(&(*list)[len(*list)-1], k, unquote(v), lineNo)
	}
	if len(*list) == 0 {
		return fmt.Errorf("line %d: field before list item in waivers", lineNo)
	}
	k, v, ok := splitKV(trimmed)
	if !ok {
		return fmt.Errorf("line %d: expected key: value in waivers", lineNo)
	}
	return setWaiverField(&(*list)[len(*list)-1], k, unquote(v), lineNo)
}

func setCap(c *Caps, k string, n int) error {
	switch k {
	case "cmd_loc":
		c.CmdLOC = n
	case "cmd_methods":
		c.CmdMethods = n
	case "god_methods":
		c.GodMethods = n
	case "god_files":
		c.GodFiles = n
	case "file_loc":
		c.FileLOC = n
	case "test_only_loc":
		c.TestOnlyLOC = n
	case "parallel_loc":
		c.ParallelLOC = n
	default:
		return fmt.Errorf("unknown cap %q", k)
	}
	return nil
}

func setSlack(s *Slack, k string, n int) error {
	switch k {
	case "file_loc":
		s.FileLOC = n
	case "cmd_loc":
		s.CmdLOC = n
	case "god_methods":
		s.GodMethods = n
	case "freeze_loc":
		s.FreezeLOC = n
	default:
		return fmt.Errorf("unknown slack %q", k)
	}
	return nil
}

func setWindow(w *Window, k string, n int) error {
	switch k {
	case "commits":
		w.Commits = n
	case "max_added":
		w.MaxAdded = n
	case "min_del_pct":
		w.MinDelPct = n
	case "file_growth":
		w.FileGrowth = n
	case "cmd_growth":
		w.CmdGrowth = n
	case "freeze_growth":
		w.FreezeGrowth = n
	case "churn_commits":
		w.ChurnCommits = n
	case "max_new_dirs":
		w.MaxNewDirs = n
	case "god_methods":
		w.GodMethods = n
	default:
		return fmt.Errorf("unknown window %q", k)
	}
	return nil
}

func setFreezeField(f *FreezeRule, k, v string, lineNo int) error {
	switch k {
	case "path":
		f.Path = v
	case "reason":
		f.Reason = v
	default:
		return fmt.Errorf("line %d: unknown freeze field %q", lineNo, k)
	}
	return nil
}

func setImportField(r *ImportRule, k, v string, lineNo int) error {
	switch k {
	case "from":
		r.From = v
	case "to":
		r.To = v
	case "reason":
		r.Reason = v
	default:
		return fmt.Errorf("line %d: unknown forbid_imports field %q", lineNo, k)
	}
	return nil
}

func setWaiverField(w *Waiver, k, v string, lineNo int) error {
	switch k {
	case "rule":
		w.Rule = v
	case "target":
		w.Target = v
	case "reason":
		w.Reason = v
	default:
		return fmt.Errorf("line %d: unknown waivers field %q", lineNo, k)
	}
	return nil
}

func parseProtectLine(list *[]ProtectRule, trimmed string, indent int, inAllowFiles *bool, itemIndent *int, lineNo int) error {
	if strings.HasPrefix(trimmed, "- ") {
		if *inAllowFiles && indent > *itemIndent && len(*list) > 0 {
			item := unquote(strings.TrimPrefix(trimmed, "- "))
			cur := &(*list)[len(*list)-1]
			cur.AllowFiles = append(cur.AllowFiles, item)
			return nil
		}
		*inAllowFiles = false
		*itemIndent = indent
		*list = append(*list, ProtectRule{})
		item := strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))
		if item == "" {
			return nil
		}
		k, v, ok := splitKV(item)
		if !ok {
			return fmt.Errorf("line %d: expected key: value in protect", lineNo)
		}
		return setProtectField(&(*list)[len(*list)-1], k, v, inAllowFiles, lineNo)
	}
	*inAllowFiles = false
	if len(*list) == 0 {
		return fmt.Errorf("line %d: field before list item in protect", lineNo)
	}
	k, v, ok := splitKV(trimmed)
	if !ok {
		return fmt.Errorf("line %d: expected key: value in protect", lineNo)
	}
	return setProtectField(&(*list)[len(*list)-1], k, v, inAllowFiles, lineNo)
}

func setProtectField(p *ProtectRule, k, rawVal string, inAllowFiles *bool, lineNo int) error {
	switch k {
	case "path":
		p.Path = unquote(rawVal)
	case "reason":
		p.Reason = unquote(rawVal)
	case "allow_files":
		v := strings.TrimSpace(rawVal)
		if v == "" {
			*inAllowFiles = true
			return nil
		}
		items, err := parseInlineStringList(v)
		if err != nil {
			return fmt.Errorf("line %d: invalid allow_files: %w", lineNo, err)
		}
		p.AllowFiles = append(p.AllowFiles, items...)
	case "max_files":
		n, err := strconv.Atoi(unquote(rawVal))
		if err != nil || n < 0 {
			return fmt.Errorf("line %d: invalid integer %q for protect.max_files", lineNo, rawVal)
		}
		p.MaxFiles = n
	case "max_loc":
		n, err := strconv.Atoi(unquote(rawVal))
		if err != nil || n < 0 {
			return fmt.Errorf("line %d: invalid integer %q for protect.max_loc", lineNo, rawVal)
		}
		p.MaxLOC = n
	default:
		return fmt.Errorf("line %d: unknown protect field %q", lineNo, k)
	}
	return nil
}

func parseInlineStringList(s string) ([]string, error) {
	if !strings.HasPrefix(s, "[") || !strings.HasSuffix(s, "]") {
		return nil, fmt.Errorf("expected inline list [...]")
	}
	inner := strings.TrimSpace(s[1 : len(s)-1])
	if inner == "" {
		return nil, nil
	}
	var out []string
	var cur strings.Builder
	var inSingle, inDouble bool
	for i := 0; i < len(inner); i++ {
		ch := inner[i]
		switch ch {
		case '\'':
			if !inDouble {
				inSingle = !inSingle
			}
			cur.WriteByte(ch)
		case '"':
			if !inSingle && (i == 0 || inner[i-1] != '\\') {
				inDouble = !inDouble
			}
			cur.WriteByte(ch)
		case ',':
			if !inSingle && !inDouble {
				out = append(out, unquote(cur.String()))
				cur.Reset()
				continue
			}
			cur.WriteByte(ch)
		default:
			cur.WriteByte(ch)
		}
	}
	if inSingle || inDouble {
		return nil, fmt.Errorf("unterminated quote in inline list")
	}
	if tail := strings.TrimSpace(cur.String()); tail != "" {
		out = append(out, unquote(tail))
	}
	return out, nil
}
