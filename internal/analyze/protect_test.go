package analyze

import (
	"testing"

	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
)

func makeProtectReport(files map[string]int) model.Report {
	return model.Report{
		FileCount: len(files),
		FileLOC:   files,
	}
}

func violationKeys(viols []model.Violation) map[string]model.Violation {
	out := map[string]model.Violation{}
	for _, v := range viols {
		out[v.Rule+":"+v.Target] = v
	}
	return out
}

func TestProtect_GlobPerDirIsolation(t *testing.T) {
	cfg := config.Default()
	cfg.Protect = []config.ProtectRule{
		{
			Path:       "cmd/*",
			AllowFiles: []string{"main.go"},
			MaxFiles:   1,
			MaxLOC:     100,
			Reason:     "thin cmd",
		},
	}
	rep := makeProtectReport(map[string]int{
		"cmd/mp/main.go":        60,
		"cmd/matryos/main.go":   50,
		"cmd/matryos/helper.go": 20,
		"cmd/big/main.go":       120,
		"internal/app/extra.go": 200,
	})
	got := violationKeys(ScanViolations(rep, cfg))
	if len(got) != 3 {
		t.Fatalf("got %d violations %v, want 3", len(got), got)
	}
	for _, want := range []string{
		"protect-file:cmd/matryos/helper.go",
		"protect-files:cmd/matryos",
		"protect-loc:cmd/big",
	} {
		if _, ok := got[want]; !ok {
			t.Errorf("missing violation %q in %v", want, got)
		}
	}
	if _, ok := got["protect-loc:cmd/mp"]; ok {
		t.Errorf("cmd/mp should be isolated under max_loc")
	}
}

func TestProtect_ExactDirAndFile(t *testing.T) {
	cfg := config.Default()
	cfg.Protect = []config.ProtectRule{
		{
			Path:       "internal/loop",
			AllowFiles: []string{"loop.go"},
			MaxFiles:   1,
			MaxLOC:     80,
		},
		{
			Path:   "internal/core/punchcard.go",
			MaxLOC: 200,
		},
	}
	rep := makeProtectReport(map[string]int{
		"internal/loop/loop.go":      50,
		"internal/loop/sub/extra.go": 40,
		"internal/core/punchcard.go": 205,
		"internal/core/other.go":     500,
	})
	got := violationKeys(ScanViolations(rep, cfg))
	if len(got) != 4 {
		t.Fatalf("got %d violations %v, want 4", len(got), got)
	}
	for _, want := range []string{
		"protect-file:internal/loop/sub/extra.go",
		"protect-files:internal/loop",
		"protect-loc:internal/loop",
		"protect-loc:internal/core/punchcard.go",
	} {
		if _, ok := got[want]; !ok {
			t.Errorf("missing violation %q in %v", want, got)
		}
	}
}

func TestProtect_DiffGrandfatherVsGrowth(t *testing.T) {
	cfg := config.Default()
	cfg.Protect = []config.ProtectRule{
		{
			Path:       "cmd/*",
			AllowFiles: []string{"main.go"},
			MaxFiles:   1,
			MaxLOC:     100,
		},
	}
	base := makeProtectReport(map[string]int{
		"cmd/same/main.go":    120,
		"cmd/same/legacy.go":  30,
		"cmd/grown/main.go":   120,
		"cmd/grown/legacy.go": 30,
	})
	// Grandfathered: unchanged or shrunk -> 0 violations.
	shrunk := makeProtectReport(map[string]int{
		"cmd/same/main.go":    110,
		"cmd/same/legacy.go":  30,
		"cmd/grown/main.go":   120,
		"cmd/grown/legacy.go": 25,
	})
	if viols := Diff(base, shrunk, cfg); len(viols) != 0 {
		t.Fatalf("expected 0 grandfathered violations, got %+v", viols)
	}

	// Growth & new disallowed file -> all fail with zero slack.
	head := makeProtectReport(map[string]int{
		"cmd/same/main.go":    120,
		"cmd/same/legacy.go":  30,
		"cmd/grown/main.go":   121,
		"cmd/grown/legacy.go": 31,
		"cmd/grown/new.go":    1,
	})
	got := violationKeys(Diff(base, head, cfg))
	for _, want := range []string{
		"protect-file:cmd/grown/legacy.go",
		"protect-file:cmd/grown/new.go",
		"protect-files:cmd/grown",
		"protect-loc:cmd/grown",
	} {
		if _, ok := got[want]; !ok {
			t.Errorf("missing diff violation %q in %v", want, got)
		}
	}
	if len(got) != 4 {
		t.Fatalf("got %d diff violations %v, want 4", len(got), got)
	}
}

func TestProtect_WindowAndWaivers(t *testing.T) {
	cfg := config.Default()
	cfg.Protect = []config.ProtectRule{
		{
			Path:       "cmd/*",
			AllowFiles: []string{"main.go"},
			MaxFiles:   1,
			MaxLOC:     100,
		},
	}
	cfg.Waivers = []config.Waiver{
		{Rule: "protect-file", Target: "cmd/app/waived.go", Reason: "allowed legacy"},
		{Rule: "protect-files", Target: "cmd/app", Reason: "allowed two files"},
		{Rule: "protect-loc", Target: "cmd/app", Reason: "temporary waiver"},
	}
	base := makeProtectReport(map[string]int{
		"cmd/app/main.go": 50,
		"cmd/bad/main.go": 90,
	})
	head := makeProtectReport(map[string]int{
		"cmd/app/main.go":   90,
		"cmd/app/waived.go": 30,
		"cmd/bad/main.go":   105,
		"cmd/bad/extra.go":  5,
	})
	win := EvaluateWindow(base, head, WindowStats{Commits: 5}, cfg)
	got := violationKeys(win.Violations)
	for _, want := range []string{
		"protect-file:cmd/bad/extra.go",
		"protect-files:cmd/bad",
		"protect-loc:cmd/bad",
	} {
		if _, ok := got[want]; !ok {
			t.Errorf("missing window violation %q in %v", want, got)
		}
	}
	if len(got) != 3 {
		t.Fatalf("got %d window violations %v, want 3 (waived cmd/app should be skipped)", len(got), got)
	}
}

func TestProtect_ReviewEdgeCases(t *testing.T) {
	t.Run("zero-LOC grandfathered file and dot-slash key", func(t *testing.T) {
		cfg := config.Default()
		cfg.Protect = []config.ProtectRule{{Path: "pkg", AllowFiles: []string{"api.py"}}}
		base := makeProtectReport(map[string]int{"./pkg/__init__.py": 0, "pkg/api.py": 10})
		head := makeProtectReport(map[string]int{"pkg/__init__.py": 0, "pkg/api.py": 10})
		if viols := Diff(base, head, cfg); len(viols) != 0 {
			t.Fatalf("expected 0 violations for unchanged 0-LOC file, got %+v", viols)
		}
	})

	t.Run("file glob and direct file under dir glob", func(t *testing.T) {
		cfg := config.Default()
		cfg.Protect = []config.ProtectRule{
			{Path: "cmd/*/main.go", MaxLOC: 5},
			{Path: "cmd/*", AllowFiles: []string{"main.go"}},
		}
		rep := makeProtectReport(map[string]int{
			"cmd/app/main.go": 10,
			"cmd/stray.go":    3,
		})
		got := violationKeys(ScanViolations(rep, cfg))
		for _, want := range []string{
			"protect-loc:cmd/app/main.go",
			"protect-file:cmd/stray.go",
		} {
			if _, ok := got[want]; !ok {
				t.Errorf("missing %q in %v", want, got)
			}
		}
	})

	t.Run("root dot path matches whole repo", func(t *testing.T) {
		cfg := config.Default()
		cfg.Protect = []config.ProtectRule{{Path: ".", MaxLOC: 10}}
		rep := makeProtectReport(map[string]int{"a.go": 6, "sub/b.go": 6})
		got := violationKeys(ScanViolations(rep, cfg))
		if _, ok := got["protect-loc:."]; !ok {
			t.Fatalf("expected protect-loc:., got %v", got)
		}
	})
}
