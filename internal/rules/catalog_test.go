package rules

import (
	"strings"
	"testing"
)

func TestCatalog_Valid(t *testing.T) {
	cat := Load()
	if len(cat.Rules) < 20 {
		t.Fatalf("expected >= 20 rules, got %d", len(cat.Rules))
	}
	if got := len(cat.UniversalContractRules()); got < 8 {
		t.Fatalf("expected >= 8 universal contract rules, got %d", got)
	}
	if !cat.IsJunkStem("utils") || !cat.IsJunkStem("helpers") || cat.IsJunkStem("server") {
		t.Fatalf("unexpected junk stem check")
	}
	for _, lang := range []string{"go", "ts", "py"} {
		if len(cat.Suppressors(lang)) == 0 {
			t.Fatalf("missing suppress markers for %s", lang)
		}
	}
	if cat.DefaultMode("code_golf") != "error" {
		t.Fatalf("expected code_golf default error, got %q", cat.DefaultMode("code_golf"))
	}
	if cat.DefaultMode("tsx-components-per-file") != "warn" {
		t.Fatalf("expected tsx-components-per-file default warn, got %q", cat.DefaultMode("tsx-components-per-file"))
	}
}

func TestParse_InvalidCatalog(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"unknown_section", "bogus:\n  - foo\n", "unknown section"},
		{"field_before_entry", "rules:\n  scope: go\n", "field before rule entry"},
		{"missing_colon", "rules:\n  - id\n", "expected key: value"},
		{"unknown_rule_field", "rules:\n  - id: a\n    nope: 1\n", "unknown rule field"},
		{"missing_id", "rules:\n  - default_mode: warn\n", "rule missing id"},
		{"duplicate_id", "rules:\n  - id: dup\n    default_mode: warn\n  - id: dup\n    default_mode: error\n", "duplicate rule"},
		{"invalid_mode", "rules:\n  - id: bad\n    default_mode: strict\n", "invalid default_mode"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse(tc.src)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Parse() error = %v, want substring %q", err, tc.want)
			}
		})
	}
}
