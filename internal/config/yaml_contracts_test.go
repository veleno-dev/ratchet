package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestContractsYAML_ValidAndDefaults(t *testing.T) {
	dir := t.TempDir()
	yamlText := `
version: 1
must_be_in_sync:
  - paths: ["a.yaml", "b.yaml"]
    reason: "keep in sync"
  - paths:
      - "schema/*.sql"
      - "docs/schema.md"
    mode: "error"
changed_with:
  - when: "api/**"
    expect: "docs/api.md"
    reason: "update docs"
append_only:
  - "migrations/*.sql"
  - path: "CHANGELOG.md"
    mode: "off"
    reason: "never rewrite history"
bless:
  - rule: "append-only"
    target: "CHANGELOG.md"
    commit: "abcdef1"
    reason: "fixed typo in old entry"
`
	if err := os.WriteFile(filepath.Join(dir, "ratchet.yaml"), []byte(yamlText), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir, "")
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if len(cfg.MustBeInSync) != 2 {
		t.Fatalf("len(MustBeInSync) = %d, want 2", len(cfg.MustBeInSync))
	}
	if cfg.MustBeInSync[0].Mode != "error" || len(cfg.MustBeInSync[0].Paths) != 2 || cfg.MustBeInSync[0].Reason != "keep in sync" {
		t.Fatalf("unexpected must_be_in_sync[0]: %+v", cfg.MustBeInSync[0])
	}
	if cfg.MustBeInSync[1].Mode != "error" || cfg.MustBeInSync[1].Paths[1] != "docs/schema.md" {
		t.Fatalf("unexpected must_be_in_sync[1]: %+v", cfg.MustBeInSync[1])
	}
	if len(cfg.ChangedWith) != 1 || cfg.ChangedWith[0].Mode != "error" || cfg.ChangedWith[0].Expect != "docs/api.md" {
		t.Fatalf("unexpected changed_with: %+v", cfg.ChangedWith)
	}
	if len(cfg.AppendOnly) != 2 {
		t.Fatalf("len(AppendOnly) = %d, want 2", len(cfg.AppendOnly))
	}
	if cfg.AppendOnly[0].Path != "migrations/*.sql" || cfg.AppendOnly[0].Mode != "error" {
		t.Fatalf("unexpected append_only[0]: %+v", cfg.AppendOnly[0])
	}
	if cfg.AppendOnly[1].Path != "CHANGELOG.md" || cfg.AppendOnly[1].Mode != "off" {
		t.Fatalf("unexpected append_only[1]: %+v", cfg.AppendOnly[1])
	}
	if len(cfg.Bless) != 1 || cfg.Bless[0].Commit != "abcdef1" || cfg.Bless[0].Rule != "append-only" {
		t.Fatalf("unexpected bless: %+v", cfg.Bless)
	}
}

func TestContractsJSON_ValidAndDefaults(t *testing.T) {
	dir := t.TempDir()
	jsonText := `{
  "version": 1,
  "must_be_in_sync": [{"paths": ["a.txt", "b.txt"]}],
  "changed_with": [{"when": "src/**", "expect": "README.md"}],
  "append_only": [{"path": "HISTORY.md"}],
  "bless": [{"rule": "changed-with", "target": "README.md", "commit": "0123456789abcdef", "reason": "docs updated separately"}]
}`
	path := filepath.Join(dir, "ratchet.json")
	if err := os.WriteFile(path, []byte(jsonText), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir, path)
	if err != nil {
		t.Fatalf("Load JSON failed: %v", err)
	}
	if cfg.MustBeInSync[0].Mode != "error" || cfg.ChangedWith[0].Mode != "error" || cfg.AppendOnly[0].Mode != "error" {
		t.Fatalf("unexpected default modes: sync=%q cw=%q ao=%q", cfg.MustBeInSync[0].Mode, cfg.ChangedWith[0].Mode, cfg.AppendOnly[0].Mode)
	}
}

func TestContractsYAML_ValidationErrors(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name string
		yaml string
		want string
	}{
		{"sync fewer than 2 paths", "version: 1\nmust_be_in_sync:\n  - paths: [\"a.yaml\"]\n", "at least 2 paths"},
		{"sync empty path", "version: 1\nmust_be_in_sync:\n  - paths: [\"a.yaml\", \"\"]\n", "must not be empty"},
		{"sync bad mode", "version: 1\nmust_be_in_sync:\n  - paths: [\"a.yaml\", \"b.yaml\"]\n    mode: \"fatal\"\n", "invalid mode"},
		{"changed_with missing expect", "version: 1\nchanged_with:\n  - when: \"a/**\"\n", "when and expect are required"},
		{"changed_with bad mode", "version: 1\nchanged_with:\n  - when: \"a/**\"\n    expect: \"b.md\"\n    mode: \"bad\"\n", "invalid mode"},
		{"append_only empty path", "version: 1\nappend_only:\n  - mode: \"error\"\n", "path is required"},
		{"append_only warn rejected", "version: 1\nappend_only:\n  - path: \"a.sql\"\n    mode: \"warn\"\n", "invalid mode"},
		{"bless missing target", "version: 1\nbless:\n  - rule: \"r\"\n    commit: \"abcdef1\"\n    reason: \"ok\"\n", "rule and target are required"},
		{"bless short commit", "version: 1\nbless:\n  - rule: \"r\"\n    target: \"t\"\n    commit: \"abc12\"\n    reason: \"ok\"\n", "7-40 hex"},
		{"bless non-hex commit", "version: 1\nbless:\n  - rule: \"r\"\n    target: \"t\"\n    commit: \"zzzzzzz\"\n    reason: \"ok\"\n", "7-40 hex"},
		{"bless missing reason", "version: 1\nbless:\n  - rule: \"r\"\n    target: \"t\"\n    commit: \"abcdef1\"\n", "reason is required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(filepath.Join(dir, "ratchet.yaml"), []byte(tc.yaml), 0o644); err != nil {
				t.Fatal(err)
			}
			_, err := Load(dir, "")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestParseBlessTrailer_Cases(t *testing.T) {
	cases := []struct {
		name   string
		line   string
		wantOK bool
		rule   string
		target string
		reason string
	}{
		{"standard", "Ratchet-Bless: append-only CHANGELOG.md fixed old typo", true, "append-only", "CHANGELOG.md", "fixed old typo"},
		{"lowercase prefix", "ratchet-bless: sync a.yaml intentional  split", true, "sync", "a.yaml", "intentional  split"},
		{"prefix target overlap", "Ratchet-Bless: sync sy keep reason", true, "sync", "sy", "keep reason"},
		{"double quoted target", `Ratchet-Bless: changed-with "a -> b" split across commits`, true, "changed-with", "a -> b", "split across commits"},
		{"single quoted target", "Ratchet-Bless: must-be-in-sync 'a, b' docs follow-up", true, "must-be-in-sync", "a, b", "docs follow-up"},
		{"quoted path with spaces", `Ratchet-Bless: append-only "docs/my file.md" typo fix`, true, "append-only", "docs/my file.md", "typo fix"},
		{"quoted empty target", `Ratchet-Bless: changed-with "" missing target`, false, "", "", ""},
		{"unterminated quote", `Ratchet-Bless: changed-with "a -> b missing quote`, false, "", "", ""},
		{"missing space after quote", `Ratchet-Bless: changed-with "a -> b"extra reason`, false, "", "", ""},
		{"quoted target no reason", `Ratchet-Bless: changed-with "a -> b"`, false, "", "", ""},
		{"too few fields", "Ratchet-Bless: append-only CHANGELOG.md", false, "", "", ""},
		{"wrong prefix", "Signed-off-by: dev <dev@example.com>", false, "", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ParseBlessTrailer(tc.line)
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tc.wantOK)
			}
			if !ok {
				return
			}
			if got.Rule != tc.rule || got.Target != tc.target || got.Reason != tc.reason {
				t.Fatalf("got %+v, want rule=%q target=%q reason=%q", got, tc.rule, tc.target, tc.reason)
			}
		})
	}
}
