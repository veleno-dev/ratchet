package config

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

type Caps struct {
	CmdLOC      int `json:"cmd_loc"`
	CmdMethods  int `json:"cmd_methods"`
	GodMethods  int `json:"god_methods"`
	GodFiles    int `json:"god_files"`
	FileLOC     int `json:"file_loc"`
	TestOnlyLOC int `json:"test_only_loc"`
	ParallelLOC int `json:"parallel_loc"`
}

type FreezeRule struct {
	Path   string `json:"path"`
	Reason string `json:"reason,omitempty"`
}

type ImportRule struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Reason string `json:"reason,omitempty"`
}

type Waiver struct {
	Rule   string `json:"rule"`
	Target string `json:"target"`
	Reason string `json:"reason"`
}

type Slack struct {
	FileLOC    int `json:"file_loc"`
	CmdLOC     int `json:"cmd_loc"`
	GodMethods int `json:"god_methods"`
	FreezeLOC  int `json:"freeze_loc"`
}

type Config struct {
	Version       int          `json:"version"`
	Exclude       []string     `json:"exclude"`
	Caps          Caps         `json:"caps"`
	Slack         Slack        `json:"slack"`
	Freeze        []FreezeRule `json:"freeze"`
	ForbidImports []ImportRule `json:"forbid_imports"`
	Waivers       []Waiver     `json:"waivers"`
}

func Default() Config {
	return Config{
		Version: 1,
		Caps: Caps{
			CmdLOC:      1000,
			CmdMethods:  15,
			GodMethods:  30,
			GodFiles:    4,
			FileLOC:     800,
			TestOnlyLOC: 150,
			ParallelLOC: 150,
		},
		Slack: Slack{
			FileLOC:    50,
			CmdLOC:     60,
			GodMethods: 3,
			FreezeLOC:  15,
		},
	}
}

func Load(repoRoot, explicitPath string) (Config, error) {
	cfgPath := explicitPath
	if cfgPath == "" {
		for _, name := range []string{"ratchet.yaml", "ratchet.yml", "ratchet.json"} {
			p := filepath.Join(repoRoot, name)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				cfgPath = p
				break
			}
		}
	}
	if cfgPath == "" {
		return Default(), nil
	}
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return Config{}, err
	}
	cfg := Default()
	if strings.HasSuffix(strings.ToLower(cfgPath), ".json") {
		if err := json.Unmarshal(data, &cfg); err != nil {
			return Config{}, fmt.Errorf("%s: %w", cfgPath, err)
		}
	} else {
		if err := parseYAML(data, &cfg); err != nil {
			return Config{}, fmt.Errorf("%s: %w", cfgPath, err)
		}
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, fmt.Errorf("%s: %w", cfgPath, err)
	}
	return cfg, nil
}

func (c *Config) Validate() error {
	if c.Version != 0 && c.Version != 1 {
		return fmt.Errorf("unsupported version %d (expected 1)", c.Version)
	}
	for i, f := range c.Freeze {
		if strings.TrimSpace(f.Path) == "" {
			return fmt.Errorf("freeze[%d]: path is required", i)
		}
	}
	for i, r := range c.ForbidImports {
		if strings.TrimSpace(r.From) == "" || strings.TrimSpace(r.To) == "" {
			return fmt.Errorf("forbid_imports[%d]: from and to are required", i)
		}
	}
	for i, w := range c.Waivers {
		if strings.TrimSpace(w.Rule) == "" || strings.TrimSpace(w.Target) == "" {
			return fmt.Errorf("waivers[%d]: rule and target are required", i)
		}
		if strings.TrimSpace(w.Reason) == "" {
			return fmt.Errorf("waivers[%d]: reason is required", i)
		}
	}
	return nil
}

func (c Config) IsWaived(rule, target string) bool {
	for _, w := range c.Waivers {
		if w.Rule == rule && (w.Target == target || MatchGlob(w.Target, target)) {
			return true
		}
	}
	return false
}

// MatchGlob supports '*', '?' and '**' across slash-separated paths.
func MatchGlob(pattern, value string) bool {
	pattern = strings.TrimPrefix(path.Clean(pattern), "./")
	value = strings.TrimPrefix(path.Clean(value), "./")
	if pattern == "" {
		return false
	}
	if pattern == value {
		return true
	}
	pSegs := strings.Split(pattern, "/")
	vSegs := strings.Split(value, "/")
	return matchSegs(pSegs, vSegs)
}

func matchSegs(p, v []string) bool {
	for len(p) > 0 {
		if p[0] == "**" {
			if len(p) == 1 {
				return true
			}
			for i := 0; i <= len(v); i++ {
				if matchSegs(p[1:], v[i:]) {
					return true
				}
			}
			return false
		}
		if len(v) == 0 {
			return false
		}
		ok, err := path.Match(p[0], v[0])
		if err != nil || !ok {
			return false
		}
		p, v = p[1:], v[1:]
	}
	return len(v) == 0
}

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
	if len(s) >= 2 {
		if (s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'') {
			return s[1 : len(s)-1]
		}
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
	for sc.Scan() {
		lineNo++
		raw := strings.TrimRight(stripComment(sc.Text()), " \t\r")
		if strings.TrimSpace(raw) == "" {
			continue
		}
		indent := len(raw) - len(strings.TrimLeft(raw, " "))
		if strings.HasPrefix(raw, "\t") {
			return fmt.Errorf("line %d: tabs are not allowed in ratchet.yaml", lineNo)
		}
		trimmed := strings.TrimSpace(raw)

		if indent == 0 {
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
			case "exclude", "caps", "slack", "freeze", "forbid_imports", "waivers":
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

		case "caps", "slack":
			k, v, ok := splitKV(trimmed)
			if !ok {
				return fmt.Errorf("line %d: expected key: int under %s", lineNo, section)
			}
			n, err := strconv.Atoi(unquote(v))
			if err != nil || n < 0 {
				return fmt.Errorf("line %d: invalid integer %q for %s.%s", lineNo, v, section, k)
			}
			if section == "caps" {
				err = setCap(&cfg.Caps, k, n)
			} else {
				err = setSlack(&cfg.Slack, k, n)
			}
			if err != nil {
				return fmt.Errorf("line %d: %w", lineNo, err)
			}

		case "freeze":
			if strings.HasPrefix(trimmed, "- ") {
				item := strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))
				if k, v, ok := splitKV(item); ok {
					cfg.Freeze = append(cfg.Freeze, FreezeRule{})
					if err := setFreezeField(&cfg.Freeze[len(cfg.Freeze)-1], k, unquote(v)); err != nil {
						return fmt.Errorf("line %d: %w", lineNo, err)
					}
				} else {
					cfg.Freeze = append(cfg.Freeze, FreezeRule{Path: unquote(item)})
				}
			} else {
				if len(cfg.Freeze) == 0 {
					return fmt.Errorf("line %d: field before list item in freeze", lineNo)
				}
				k, v, ok := splitKV(trimmed)
				if !ok {
					return fmt.Errorf("line %d: expected key: value in freeze", lineNo)
				}
				if err := setFreezeField(&cfg.Freeze[len(cfg.Freeze)-1], k, unquote(v)); err != nil {
					return fmt.Errorf("line %d: %w", lineNo, err)
				}
			}

		case "forbid_imports":
			if strings.HasPrefix(trimmed, "- ") {
				cfg.ForbidImports = append(cfg.ForbidImports, ImportRule{})
				item := strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))
				if item != "" {
					k, v, ok := splitKV(item)
					if !ok {
						return fmt.Errorf("line %d: expected key: value in forbid_imports", lineNo)
					}
					if err := setImportField(&cfg.ForbidImports[len(cfg.ForbidImports)-1], k, unquote(v)); err != nil {
						return fmt.Errorf("line %d: %w", lineNo, err)
					}
				}
			} else {
				if len(cfg.ForbidImports) == 0 {
					return fmt.Errorf("line %d: field before list item in forbid_imports", lineNo)
				}
				k, v, ok := splitKV(trimmed)
				if !ok {
					return fmt.Errorf("line %d: expected key: value in forbid_imports", lineNo)
				}
				if err := setImportField(&cfg.ForbidImports[len(cfg.ForbidImports)-1], k, unquote(v)); err != nil {
					return fmt.Errorf("line %d: %w", lineNo, err)
				}
			}

		case "waivers":
			if strings.HasPrefix(trimmed, "- ") {
				cfg.Waivers = append(cfg.Waivers, Waiver{})
				item := strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))
				if item != "" {
					k, v, ok := splitKV(item)
					if !ok {
						return fmt.Errorf("line %d: expected key: value in waivers", lineNo)
					}
					if err := setWaiverField(&cfg.Waivers[len(cfg.Waivers)-1], k, unquote(v)); err != nil {
						return fmt.Errorf("line %d: %w", lineNo, err)
					}
				}
			} else {
				if len(cfg.Waivers) == 0 {
					return fmt.Errorf("line %d: field before list item in waivers", lineNo)
				}
				k, v, ok := splitKV(trimmed)
				if !ok {
					return fmt.Errorf("line %d: expected key: value in waivers", lineNo)
				}
				if err := setWaiverField(&cfg.Waivers[len(cfg.Waivers)-1], k, unquote(v)); err != nil {
					return fmt.Errorf("line %d: %w", lineNo, err)
				}
			}

		default:
			return errors.New("unexpected indentation outside section")
		}
	}
	return sc.Err()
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

func setFreezeField(f *FreezeRule, k, v string) error {
	switch k {
	case "path":
		f.Path = v
	case "reason":
		f.Reason = v
	default:
		return fmt.Errorf("unknown freeze field %q", k)
	}
	return nil
}

func setImportField(r *ImportRule, k, v string) error {
	switch k {
	case "from":
		r.From = v
	case "to":
		r.To = v
	case "reason":
		r.Reason = v
	default:
		return fmt.Errorf("unknown forbid_imports field %q", k)
	}
	return nil
}

func setWaiverField(w *Waiver, k, v string) error {
	switch k {
	case "rule":
		w.Rule = v
	case "target":
		w.Target = v
	case "reason":
		w.Reason = v
	default:
		return fmt.Errorf("unknown waivers field %q", k)
	}
	return nil
}
