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
