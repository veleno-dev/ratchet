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

func TestProtectYAMLAndValidation(t *testing.T) {
	dir := t.TempDir()
	yamlText := `
version: 1
protect:
  - path: "cmd/*"
    allow_files: ["main.go", "ver.go"]
    max_files: 2
    max_loc: 300
    reason: "keep thin"
  - path: "internal/loop"
    allow_files:
      - "loop.go"
      - "state.go"
    max_files: 2
    max_loc: 400
`
	if err := os.WriteFile(filepath.Join(dir, "ratchet.yaml"), []byte(yamlText), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir, "")
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if len(cfg.Protect) != 2 {
		t.Fatalf("len(Protect) = %d, want 2", len(cfg.Protect))
	}
	r0 := cfg.Protect[0]
	if r0.Path != "cmd/*" || len(r0.AllowFiles) != 2 || r0.AllowFiles[0] != "main.go" || r0.AllowFiles[1] != "ver.go" || r0.MaxFiles != 2 || r0.MaxLOC != 300 || r0.Reason != "keep thin" {
		t.Fatalf("unexpected protect[0]: %+v", r0)
	}
	r1 := cfg.Protect[1]
	if r1.Path != "internal/loop" || len(r1.AllowFiles) != 2 || r1.AllowFiles[0] != "loop.go" || r1.AllowFiles[1] != "state.go" || r1.MaxFiles != 2 || r1.MaxLOC != 400 {
		t.Fatalf("unexpected protect[1]: %+v", r1)
	}

	invalid := []struct {
		name string
		yaml string
		want string
	}{
		{"empty path", "version: 1\nprotect:\n  - max_loc: 100\n", "path is required"},
		{"slash-only path", "version: 1\nprotect:\n  - path: \"///\"\n    max_loc: 100\n", "slash-only"},
		{"no constraints", "version: 1\nprotect:\n  - path: \"cmd/*\"\n", "at least one of allow_files, max_files, or max_loc"},
		{"empty allow_files item", "version: 1\nprotect:\n  - path: \"cmd/*\"\n    allow_files: [\"main.go\", \"\"]\n", "must not be empty"},
		{"unterminated quote", "version: 1\nprotect:\n  - path: \"cmd/*\"\n    allow_files: [\"main.go]\n", "unterminated quote"},
	}
	for _, tc := range invalid {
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

	// Trailing comma in inline allow_files is accepted without appending "".
	trailingYAML := "version: 1\nprotect:\n  - path: \"cmd/*\"\n    allow_files: [\"main.go\",]\n"
	if err := os.WriteFile(filepath.Join(dir, "ratchet.yaml"), []byte(trailingYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	tCfg, err := Load(dir, "")
	if err != nil {
		t.Fatalf("trailing comma failed: %v", err)
	}
	if len(tCfg.Protect[0].AllowFiles) != 1 || tCfg.Protect[0].AllowFiles[0] != "main.go" {
		t.Fatalf("unexpected trailing comma allow_files: %+v", tCfg.Protect[0].AllowFiles)
	}
}

func TestQualityYAML_DefaultsAndOverrides(t *testing.T) {
	def := Default().Quality
	if def.Mode != "warn" || def.MaxTestChars != 50 || def.MaxTestWords != 7 || def.MaxTestRunWords != 5 || def.MaxCognitive != 18 || def.MaxParams != 5 || def.NewFuncLOC != 90 || def.TailMinFuncs != 20 {
		t.Fatalf("unexpected quality defaults: %+v", def)
	}

	dir := t.TempDir()
	yamlText := `
version: 1
quality:
  mode: "error"
  test_name: "warn"
  func_tail: "off"
  max_cognitive: 12
  new_func_loc: 60
`
	if err := os.WriteFile(filepath.Join(dir, "ratchet.yaml"), []byte(yamlText), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir, "")
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	cases := []struct {
		rule string
		want string
	}{
		{"forbidden-suffix", "error"},
		{"test-name", "warn"},
		{"telescoping-wrapper", "error"},
		{"file-hygiene", "error"},
		{"code-golf", "error"},
		{"func-complexity", "error"},
		{"func-params", "error"},
		{"func-tail", "off"},
	}
	for _, tc := range cases {
		if got := cfg.Quality.RuleMode(tc.rule); got != tc.want {
			t.Errorf("RuleMode(%q) = %q, want %q", tc.rule, got, tc.want)
		}
	}
	if cfg.Quality.MaxCognitive != 12 || cfg.Quality.NewFuncLOC != 60 || cfg.Quality.MaxParams != 5 {
		t.Fatalf("unexpected quality thresholds: %+v", cfg.Quality)
	}
}

func TestQualityYAML_InvalidModeRejected(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name string
		yaml string
		want string
	}{
		{"bad global mode", "version: 1\nquality:\n  mode: \"strict\"\n", "quality.mode"},
		{"bad rule mode", "version: 1\nquality:\n  func_params: \"fatal\"\n", "quality.func_params"},
		{"negative threshold", "version: 1\nquality:\n  max_params: -1\n", "quality.max_params"},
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
