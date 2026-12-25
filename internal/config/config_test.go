package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadYAMLAndValidation(t *testing.T) {
	dir := t.TempDir()
	yamlText := `
version: 1
exclude:
  - "gen/**"
caps:
  cmd_loc: 500
  file_loc: 600
freeze:
  - path: "legacy/old"
    reason: "Migrating to v2"
forbid_imports:
  - from: "integrations/**"
    to: "pipeless/**"
    reason: "Keep integrations standalone"
waivers:
  - rule: "file-loc"
    target: "internal/big.go"
    reason: "Tracked in refactor"
`
	if err := os.WriteFile(filepath.Join(dir, "ratchet.yaml"), []byte(yamlText), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir, "")
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.Caps.CmdLOC != 500 || cfg.Caps.FileLOC != 600 || cfg.Caps.GodMethods != 30 {
		t.Fatalf("unexpected caps: %+v", cfg.Caps)
	}
	if len(cfg.Freeze) != 1 || cfg.Freeze[0].Path != "legacy/old" {
		t.Fatalf("unexpected freeze: %+v", cfg.Freeze)
	}
	if len(cfg.ForbidImports) != 1 || cfg.ForbidImports[0].To != "pipeless/**" {
		t.Fatalf("unexpected forbid_imports: %+v", cfg.ForbidImports)
	}
	if !cfg.IsWaived("file-loc", "internal/big.go") || cfg.IsWaived("file-loc", "internal/other.go") {
		t.Fatal("waiver matching broken")
	}
}

func TestWaiverRequiresReason(t *testing.T) {
	dir := t.TempDir()
	yamlText := `
version: 1
waivers:
  - rule: "file-loc"
    target: "foo.go"
`
	if err := os.WriteFile(filepath.Join(dir, "ratchet.yaml"), []byte(yamlText), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Load(dir, "")
	if err == nil || !strings.Contains(err.Error(), "reason is required") {
		t.Fatalf("expected reason error, got %v", err)
	}
}

func TestMatchGlob(t *testing.T) {
	cases := []struct {
		pat, val string
		want     bool
	}{
		{"pipeless/**", "pipeless/internal/shookie", true},
		{"pipeless/**", "pipeless", true},
		{"pipeless/**", "integrations/tiktok", false},
		{"internal/*/foo.go", "internal/api/foo.go", true},
		{"internal/*/foo.go", "internal/a/b/foo.go", false},
		{"**/*.generated.ts", "a/b/c.generated.ts", true},
	}
	for _, tc := range cases {
		if got := MatchGlob(tc.pat, tc.val); got != tc.want {
			t.Errorf("MatchGlob(%q, %q) = %v, want %v", tc.pat, tc.val, got, tc.want)
		}
	}
}
