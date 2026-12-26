package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseDuration(t *testing.T) {
	valid := []struct {
		in   string
		want time.Duration
	}{
		{"14d", 14 * 24 * time.Hour},
		{"2w", 14 * 24 * time.Hour},
		{"72h", 72 * time.Hour},
		{"30m", 30 * time.Minute},
		{"1.5d", 36 * time.Hour},
	}
	for _, tc := range valid {
		got, err := ParseDuration(tc.in)
		if err != nil {
			t.Errorf("ParseDuration(%q) unexpected error: %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseDuration(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
	for _, bad := range []string{"", "0d", "-2d", "-1h", "0s", "500ms", "abc", "1x2d", "1\nd", "1e20d", "NaNd", "Inf"} {
		if _, err := ParseDuration(bad); err == nil {
			t.Errorf("ParseDuration(%q) expected error, got nil", bad)
		}
	}
}

func TestWindowYAMLSinceAndGodMethods(t *testing.T) {
	dir := t.TempDir()
	yamlText := `
version: 1
window:
  since: "14d"
  god_methods: 4
`
	if err := os.WriteFile(filepath.Join(dir, "ratchet.yaml"), []byte(yamlText), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir, "")
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.Window.Since != "14d" || cfg.Window.GodMethods != 4 {
		t.Fatalf("unexpected window config: %+v", cfg.Window)
	}

	// Default god_methods is 6 when omitted.
	if def := Default(); def.Window.GodMethods != 6 {
		t.Fatalf("default Window.GodMethods = %d, want 6", def.Window.GodMethods)
	}

	// Invalid window.since rejected by Validate.
	if err := os.WriteFile(filepath.Join(dir, "ratchet.yaml"), []byte("version: 1\nwindow:\n  since: -5d\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir, ""); err == nil || !strings.Contains(err.Error(), "window.since") {
		t.Fatalf("expected window.since validation error, got %v", err)
	}
}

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
