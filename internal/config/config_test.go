package config

import (
	"encoding/json"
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
		{"unterminated quote", "version: 1\nprotect:\n  - path: \"cmd/*\"\n    allow_files: [\"main.go]\n", "yaml:"},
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
	if def.Mode != "" || def.MaxTestChars != 50 || def.MaxTestWords != 7 || def.MaxTestRunWords != 5 || def.MaxCognitive != 18 || def.MaxParams != 5 || def.NewFuncLOC != 90 || def.TailMinFuncs != 20 {
		t.Fatalf("unexpected quality defaults: %+v", def)
	}
	if def.CloneMinTokens != 45 || def.NearDupPct != 85 || def.NearDupMinLines != 25 || def.HubMinFanIn != 5 || def.HubMinFanOut != 5 || def.IslandMinFiles != 4 || def.MaxFileImportSyms != 40 {
		t.Fatalf("unexpected slice 2 quality defaults: %+v", def)
	}
	if def.HistoryCommits != 50 || def.HotspotMinChurn != 8 || def.HotspotMinCognitive != 20 || def.TempSpikeRecent != 10 || def.TempSpikeMinRecent != 4 ||
		def.CouplingMinCommits != 5 || def.CouplingMinPct != 60 || def.CouplingMaxCommitFiles != 30 || def.RefDropMinBase != 8 || def.RefExplosionMin != 12 {
		t.Fatalf("unexpected slice 3 quality defaults: %+v", def)
	}
	defaultModes := []struct {
		rule string
		want string
	}{
		{"forbidden-suffix", "error"},
		{"telescoping-wrapper", "error"},
		{"file-hygiene", "error"},
		{"code-golf", "error"},
		{"test-name", "error"},
		{"func-complexity", "error"},
		{"func-params", "error"},
		{"func-tail", "error"},
		{"ast-clone", "error"},
		{"near-duplicate", "error"},
		{"pkg-hub", "error"},
		{"pkg-island", "error"},
		{"file-import-weight", "error"},
		{"churn-hotspot", "warn"},
		{"temp-spike", "warn"},
		{"temporal-coupling", "warn"},
		{"ref-drop", "warn"},
		{"ref-explosion", "warn"},
	}
	for _, tc := range defaultModes {
		if got := def.RuleMode(tc.rule); got != tc.want {
			t.Errorf("default RuleMode(%q) = %q, want %q", tc.rule, got, tc.want)
		}
	}

	dir := t.TempDir()
	yamlText := `
version: 1
quality:
  mode: "error"
  test_name: "warn"
  func_tail: "off"
  ast_clone: "warn"
  near_duplicate: "off"
  pkg_hub: "warn"
  pkg_island: "off"
  file_import_weight: "warn"
  churn_hotspot: "error"
  temp_spike: "off"
  temporal_coupling: "warn"
  ref_drop: "error"
  ref_explosion: "off"
  max_cognitive: 12
  new_func_loc: 60
  clone_min_tokens: 60
  near_dup_pct: 90
  near_dup_min_lines: 30
  hub_min_fan_in: 6
  hub_min_fan_out: 7
  island_min_files: 5
  max_file_import_syms: 50
  history_commits: 80
  hotspot_min_churn: 10
  hotspot_min_cognitive: 24
  temp_spike_recent: 12
  temp_spike_min_recent: 5
  coupling_min_commits: 6
  coupling_min_pct: 70
  coupling_max_commit_files: 25
  ref_drop_min_base: 9
  ref_explosion_min: 15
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
		{"ast-clone", "warn"},
		{"near-duplicate", "off"},
		{"pkg-hub", "warn"},
		{"pkg-island", "off"},
		{"file-import-weight", "warn"},
		{"churn-hotspot", "error"},
		{"temp-spike", "off"},
		{"temporal-coupling", "warn"},
		{"ref-drop", "error"},
		{"ref-explosion", "off"},
	}
	for _, tc := range cases {
		if got := cfg.Quality.RuleMode(tc.rule); got != tc.want {
			t.Errorf("RuleMode(%q) = %q, want %q", tc.rule, got, tc.want)
		}
	}
	if cfg.Quality.MaxCognitive != 12 || cfg.Quality.NewFuncLOC != 60 || cfg.Quality.MaxParams != 5 {
		t.Fatalf("unexpected quality thresholds: %+v", cfg.Quality)
	}
	if cfg.Quality.CloneMinTokens != 60 || cfg.Quality.NearDupPct != 90 || cfg.Quality.NearDupMinLines != 30 ||
		cfg.Quality.HubMinFanIn != 6 || cfg.Quality.HubMinFanOut != 7 || cfg.Quality.IslandMinFiles != 5 || cfg.Quality.MaxFileImportSyms != 50 {
		t.Fatalf("unexpected slice 2 quality thresholds: %+v", cfg.Quality)
	}
	if cfg.Quality.HistoryCommits != 80 || cfg.Quality.HotspotMinChurn != 10 || cfg.Quality.HotspotMinCognitive != 24 ||
		cfg.Quality.TempSpikeRecent != 12 || cfg.Quality.TempSpikeMinRecent != 5 || cfg.Quality.CouplingMinCommits != 6 ||
		cfg.Quality.CouplingMinPct != 70 || cfg.Quality.CouplingMaxCommitFiles != 25 || cfg.Quality.RefDropMinBase != 9 || cfg.Quality.RefExplosionMin != 15 {
		t.Fatalf("unexpected slice 3 quality thresholds: %+v", cfg.Quality)
	}
}

func TestQualityYAML_GlobalOffDisablesAll(t *testing.T) {
	dir := t.TempDir()
	yamlText := "version: 1\nquality:\n  mode: \"off\"\n"
	if err := os.WriteFile(filepath.Join(dir, "ratchet.yaml"), []byte(yamlText), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir, "")
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	rules := []string{
		"forbidden-suffix", "telescoping-wrapper", "file-hygiene", "code-golf",
		"test-name", "func-complexity", "func-params", "func-tail",
		"ast-clone", "near-duplicate", "pkg-hub", "pkg-island", "file-import-weight",
		"churn-hotspot", "temp-spike", "temporal-coupling", "ref-drop", "ref-explosion",
	}
	for _, rule := range rules {
		if got := cfg.Quality.RuleMode(rule); got != "off" {
			t.Errorf("RuleMode(%q) = %q, want off", rule, got)
		}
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
		{"bad slice 2 rule mode", "version: 1\nquality:\n  ast_clone: \"fatal\"\n", "quality.ast_clone"},
		{"negative threshold", "version: 1\nquality:\n  max_params: -1\n", "quality.max_params"},
		{"negative slice 2 threshold", "version: 1\nquality:\n  clone_min_tokens: -5\n", "quality.clone_min_tokens"},
		{"near dup pct over 100", "version: 1\nquality:\n  near_dup_pct: 101\n", "quality.near_dup_pct"},
		{"bad slice 3 rule mode", "version: 1\nquality:\n  churn_hotspot: \"fatal\"\n", "quality.churn_hotspot"},
		{"negative slice 3 threshold", "version: 1\nquality:\n  history_commits: -1\n", "quality.history_commits"},
		{"coupling min pct over 100", "version: 1\nquality:\n  coupling_min_pct: 101\n", "quality.coupling_min_pct"},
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

func TestQualityJSON_RuleModesNormalized(t *testing.T) {
	var q Quality
	raw := `{"rule_modes":{"code_golf":"warn","py_broad_except":"error"}}`
	if err := json.Unmarshal([]byte(raw), &q); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if got := q.RuleMode("code-golf"); got != "warn" {
		t.Errorf("pre-Validate RuleMode(code-golf) = %q, want warn", got)
	}
	if err := q.Validate(); err != nil {
		t.Fatalf("Validate failed: %v", err)
	}
	if _, rawExists := q.RuleModes["code_golf"]; rawExists {
		t.Errorf("expected snake_case key removed after Validate: %+v", q.RuleModes)
	}
	if got := q.RuleModes["code-golf"]; got != "warn" {
		t.Errorf("RuleModes[code-golf] = %q, want warn", got)
	}
	if got := q.RuleMode("py-broad-except"); got != "error" {
		t.Errorf("RuleMode(py-broad-except) = %q, want error", got)
	}
}

func TestCapsYAML_FileLOCTsx(t *testing.T) {
	dir := t.TempDir()
	yamlText := "version: 1\ncaps:\n  file_loc: 400\n  file_loc_tsx: 200\n"
	if err := os.WriteFile(filepath.Join(dir, "ratchet.yaml"), []byte(yamlText), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir, "")
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if got := cfg.Caps.FileLOCFor("src/App.tsx"); got != 200 {
		t.Errorf("FileLOCFor(App.tsx) = %d, want 200", got)
	}
	if got := cfg.Caps.FileLOCFor("src/util.ts"); got != 400 {
		t.Errorf("FileLOCFor(util.ts) = %d, want 400", got)
	}
}

func TestLoadYAML_EdgeCases(t *testing.T) {
	dir := t.TempDir()
	t.Run("empty_file_uses_defaults", func(t *testing.T) {
		if err := os.WriteFile(filepath.Join(dir, "ratchet.yaml"), []byte("# comment only\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg, err := Load(dir, "")
		if err != nil {
			t.Fatalf("Load failed: %v", err)
		}
		if cfg.Caps.FileLOC != Default().Caps.FileLOC {
			t.Fatalf("expected defaults, got %+v", cfg.Caps)
		}
	})
	t.Run("scalar_freeze_and_null_caps", func(t *testing.T) {
		raw := "version: 1\ncaps:\nfreeze:\n  - legacy/a\n"
		if err := os.WriteFile(filepath.Join(dir, "ratchet.yaml"), []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg, err := Load(dir, "")
		if err != nil {
			t.Fatalf("Load failed: %v", err)
		}
		if len(cfg.Freeze) != 1 || cfg.Freeze[0].Path != "legacy/a" {
			t.Fatalf("unexpected freeze: %+v", cfg.Freeze)
		}
	})
	t.Run("rejects_unknown_top_level_key", func(t *testing.T) {
		if err := os.WriteFile(filepath.Join(dir, "ratchet.yaml"), []byte("version: 1\nbogus: true\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(dir, ""); err == nil || !strings.Contains(err.Error(), "bogus") {
			t.Fatalf("expected unknown field error, got %v", err)
		}
	})
	t.Run("rejects_negative_window_commits", func(t *testing.T) {
		if err := os.WriteFile(filepath.Join(dir, "ratchet.yaml"), []byte("version: 1\nwindow:\n  commits: -3\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(dir, ""); err == nil || !strings.Contains(err.Error(), "window.commits") {
			t.Fatalf("expected negative window.commits error, got %v", err)
		}
	})
}
