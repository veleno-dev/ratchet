package config

import (
	"fmt"
	"strings"
)

func (c *Config) validateContracts() error {
	if err := validateSyncGroups(c.MustBeInSync); err != nil {
		return err
	}
	if err := validateChangedWith(c.ChangedWith); err != nil {
		return err
	}
	if err := validateAppendOnly(c.AppendOnly); err != nil {
		return err
	}
	return validateBless(c.Bless)
}

func validateSyncGroups(rules []SyncGroupRule) error {
	for i := range rules {
		rule := &rules[i]
		if len(rule.Paths) < 2 {
			return fmt.Errorf("must_be_in_sync[%d]: at least 2 paths are required", i)
		}
		for j, pattern := range rule.Paths {
			if strings.TrimSpace(pattern) == "" {
				return fmt.Errorf("must_be_in_sync[%d]: paths[%d] must not be empty", i, j)
			}
		}
		if !validQualityMode(rule.Mode) {
			return fmt.Errorf("must_be_in_sync[%d]: invalid mode %q (expected off, warn, or error)", i, rule.Mode)
		}
		if rule.Mode == "" {
			rule.Mode = "warn"
		}
	}
	return nil
}

func validateChangedWith(rules []ChangedWithRule) error {
	for i := range rules {
		rule := &rules[i]
		if strings.TrimSpace(rule.When) == "" || strings.TrimSpace(rule.Expect) == "" {
			return fmt.Errorf("changed_with[%d]: when and expect are required", i)
		}
		if !validQualityMode(rule.Mode) {
			return fmt.Errorf("changed_with[%d]: invalid mode %q (expected off, warn, or error)", i, rule.Mode)
		}
		if rule.Mode == "" {
			rule.Mode = "warn"
		}
	}
	return nil
}

func validateAppendOnly(rules []AppendOnlyRule) error {
	for i := range rules {
		rule := &rules[i]
		if strings.TrimSpace(rule.Path) == "" {
			return fmt.Errorf("append_only[%d]: path is required", i)
		}
		if !validQualityMode(rule.Mode) {
			return fmt.Errorf("append_only[%d]: invalid mode %q (expected off, warn, or error)", i, rule.Mode)
		}
		if rule.Mode == "" {
			rule.Mode = "error"
		}
	}
	return nil
}

func validateBless(rules []BlessOverride) error {
	for i, bless := range rules {
		if strings.TrimSpace(bless.Rule) == "" || strings.TrimSpace(bless.Target) == "" {
			return fmt.Errorf("bless[%d]: rule and target are required", i)
		}
		if !isValidHexCommit(bless.Commit) {
			return fmt.Errorf("bless[%d]: commit must be 7-40 hex chars", i)
		}
		if strings.TrimSpace(bless.Reason) == "" {
			return fmt.Errorf("bless[%d]: reason is required", i)
		}
	}
	return nil
}

func isValidHexCommit(commit string) bool {
	trimmed := strings.TrimSpace(commit)
	if len(trimmed) < 7 || len(trimmed) > 40 {
		return false
	}
	for i := 0; i < len(trimmed); i++ {
		ch := trimmed[i]
		isDigit := ch >= '0' && ch <= '9'
		isLowerHex := ch >= 'a' && ch <= 'f'
		isUpperHex := ch >= 'A' && ch <= 'F'
		if !isDigit && !isLowerHex && !isUpperHex {
			return false
		}
	}
	return true
}

func parseQuotedToken(s string) (token, rest string, ok bool) {
	quote := s[0]
	for i := 1; i < len(s); i++ {
		if s[i] == quote {
			after := s[i+1:]
			if after != "" && after[0] != ' ' && after[0] != '\t' {
				return "", "", false
			}
			return s[1:i], strings.TrimSpace(after), true
		}
	}
	return "", "", false
}

func splitBlessToken(s string) (token, rest string, ok bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", "", false
	}
	if s[0] == '"' || s[0] == '\'' {
		return parseQuotedToken(s)
	}
	idx := strings.IndexAny(s, " \t")
	if idx < 0 {
		return s, "", true
	}
	return s[:idx], strings.TrimSpace(s[idx+1:]), true
}

// ParseBlessTrailer parses "Ratchet-Bless: <rule> <target> <reason>" with a case-insensitive prefix.
// The target may be single- or double-quoted when it contains spaces.
func ParseBlessTrailer(line string) (BlessOverride, bool) {
	trimmed := strings.TrimSpace(line)
	const prefix = "ratchet-bless:"
	if len(trimmed) < len(prefix) || !strings.EqualFold(trimmed[:len(prefix)], prefix) {
		return BlessOverride{}, false
	}
	rule, afterRule, ok := splitBlessToken(trimmed[len(prefix):])
	if !ok || rule == "" || afterRule == "" {
		return BlessOverride{}, false
	}
	target, reason, ok := splitBlessToken(afterRule)
	if !ok || target == "" || reason == "" {
		return BlessOverride{}, false
	}
	return BlessOverride{Rule: rule, Target: target, Reason: reason}, true
}

func parseContractLine(cfg *Config, line yamlLine) error {
	switch line.section {
	case "must_be_in_sync":
		return parseNestedListLine(&cfg.MustBeInSync, line, func(r *SyncGroupRule, s string) { r.Paths = append(r.Paths, s) }, setSyncGroupField)
	case "changed_with":
		return parseObjectListLine(&cfg.ChangedWith, line, setChangedWithField)
	case "append_only":
		return parseScalarOrObjectListLine(&cfg.AppendOnly, line, func(s string) AppendOnlyRule { return AppendOnlyRule{Path: s} }, setAppendOnlyField)
	case "bless":
		return parseObjectListLine(&cfg.Bless, line, setBlessField)
	default:
		return fmt.Errorf("line %d: unknown contract section %q", line.lineNo, line.section)
	}
}

func setSyncGroupField(rule *SyncGroupRule, key, rawVal string, inPaths *bool, lineNo int) error {
	switch key {
	case "paths":
		trimmed := strings.TrimSpace(rawVal)
		if trimmed == "" {
			*inPaths = true
			return nil
		}
		items, err := parseInlineStringList(trimmed)
		if err != nil {
			return fmt.Errorf("line %d: invalid paths: %w", lineNo, err)
		}
		rule.Paths = append(rule.Paths, items...)
	case "mode":
		rule.Mode = unquote(rawVal)
	case "reason":
		rule.Reason = unquote(rawVal)
	default:
		return fmt.Errorf("line %d: unknown must_be_in_sync field %q", lineNo, key)
	}
	return nil
}

func setChangedWithField(rule *ChangedWithRule, key, val string, lineNo int) error {
	switch key {
	case "when":
		rule.When = val
	case "expect":
		rule.Expect = val
	case "mode":
		rule.Mode = val
	case "reason":
		rule.Reason = val
	default:
		return fmt.Errorf("line %d: unknown changed_with field %q", lineNo, key)
	}
	return nil
}

func setAppendOnlyField(rule *AppendOnlyRule, key, val string, lineNo int) error {
	switch key {
	case "path":
		rule.Path = val
	case "mode":
		rule.Mode = val
	case "reason":
		rule.Reason = val
	default:
		return fmt.Errorf("line %d: unknown append_only field %q", lineNo, key)
	}
	return nil
}

func setBlessField(bless *BlessOverride, key, val string, lineNo int) error {
	switch key {
	case "rule":
		bless.Rule = val
	case "target":
		bless.Target = val
	case "commit":
		bless.Commit = val
	case "reason":
		bless.Reason = val
	default:
		return fmt.Errorf("line %d: unknown bless field %q", lineNo, key)
	}
	return nil
}
