package analyze_test

import (
	"strings"
	"testing"

	"github.com/veleno-dev/ratchet/internal/analyze"
	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
)

func TestEvaluateWindowCatchesCumulativeCreepAndBloatBudget(t *testing.T) {
	cfg := config.Default()
	cfg.Caps.FileLOC = 100
	cfg.Caps.CmdLOC = 100
	cfg.Freeze = []config.FreezeRule{{Path: "legacy", Reason: "migrating"}}
	cfg.Window = config.Window{
		Commits:      10,
		MaxAdded:     5000,
		MinDelPct:    10,
		FileGrowth:   80,
		CmdGrowth:    80,
		FreezeGrowth: 25,
		ChurnCommits: 4,
		MaxNewDirs:   3,
	}

	baseFiles := []model.SourceFile{
		{Path: "go.mod", Data: []byte("module example.com/app\n")},
		{Path: "cmd/app/main.go", Data: []byte("package main\nfunc main() {}\n" + strings.Repeat("// pad\n", 110))},
		{Path: "internal/core/big.go", Data: []byte("package core\n" + strings.Repeat("var x = 1\n", 120))},
		{Path: "legacy/old.py", Data: []byte(strings.Repeat("x = 1\n", 20))},
	}
	headFiles := []model.SourceFile{
		{Path: "go.mod", Data: []byte("module example.com/app\n")},
		{Path: "cmd/app/main.go", Data: []byte("package main\nfunc main() {}\n" + strings.Repeat("// pad\n", 200))},
		// Grew +40 LOC (under FileGrowth=80) across 5 separate commits (>= ChurnCommits=4)!
		{Path: "internal/core/big.go", Data: []byte("package core\n" + strings.Repeat("var x = 1\n", 160))},
		{Path: "legacy/old.py", Data: []byte(strings.Repeat("x = 1\n", 50))},
		// 3 new prod dirs with 0 deleted!
		{Path: "internal/a/a.go", Data: []byte("package a\n")},
		{Path: "internal/b/b.go", Data: []byte("package b\n")},
		{Path: "internal/c/c.go", Data: []byte("package c\n")},
	}

	wrep := analyze.EvaluateWindow(
		analyze.Analyze(baseFiles, cfg),
		analyze.Analyze(headFiles, cfg),
		analyze.WindowStats{
			BaseSHA:           "aaaaaaa",
			HeadSHA:           "bbbbbbb",
			Commits:           10,
			Added:             6000,
			Deleted:           200, // 3% < 10%
			FileGrowthCommits: map[string]int{"internal/core/big.go": 5},
		},
		cfg,
	)

	for _, want := range []string{
		"window-bloat-budget",
		"window-file-creep",
		"window-cmd-creep",
		"window-freeze-creep",
		"window-dir-fanout",
	} {
		if !hasRule(wrep.Violations, want) {
			t.Errorf("expected rule %q to fire, got %+v", want, wrep.Violations)
		}
	}
}

func TestEvaluateWindowStructuralRulesAndFirstCapCross(t *testing.T) {
	cfg := config.Default()
	cfg.Caps.FileLOC = 50
	cfg.Caps.CmdLOC = 40
	cfg.Caps.GodMethods = 5
	cfg.Caps.TestOnlyLOC = 20
	cfg.Caps.ParallelLOC = 20
	cfg.Window.FileGrowth = 500
	cfg.Window.CmdGrowth = 500
	cfg.Window.GodMethods = 2
	cfg.ForbidImports = []config.ImportRule{{From: "internal/a/**", To: "internal/b/**", Reason: "boundary"}}
	cfg.Waivers = []config.Waiver{{Rule: "unwired-pkg", Target: "internal/waived", Reason: "known"}}

	baseFiles := []model.SourceFile{
		{Path: "go.mod", Data: []byte("module example.com/app\n")},
		{Path: "cmd/app/main.go", Data: []byte("package main\nfunc main() {}\n" + strings.Repeat("// pad\n", 20))},
		{Path: "internal/core/small.go", Data: []byte("package core\n" + strings.Repeat("var x = 1\n", 30))},
		{Path: "internal/a/a.go", Data: []byte("package a\nfunc A() {}\n")},
		{Path: "internal/b/b.go", Data: []byte("package b\nfunc B() {}\n")},
	}
	headFiles := []model.SourceFile{
		{Path: "go.mod", Data: []byte("module example.com/app\n")},
		// First cap cross on cmd/app (22 -> 45, delta +23 < CmdGrowth=500)
		{Path: "cmd/app/main.go", Data: []byte("package main\nfunc main() {}\n" + strings.Repeat("// pad\n", 43))},
		// First cap cross on internal/core/small.go (31 -> 55, delta +24 < FileGrowth=500)
		{Path: "internal/core/small.go", Data: []byte("package core\n" + strings.Repeat("var x = 1\n", 54))},
		// New god-type (10 methods >= 2*GodMethods=5 in 1 file)
		{Path: "internal/god/god.go", Data: []byte(genGoMethods("god", "Hub", 10, 1))},
		// New test-only prod type
		{Path: "internal/fake/fake.go", Data: []byte(genGoMethods("fake", "FakeStore", 5, 3))},
		{Path: "internal/fake/fake_test.go", Data: []byte("package fake\nimport \"testing\"\nfunc TestF(t *testing.T) { var f FakeStore; f.M0() }\n")},
		// New parallel-impl pair
		{Path: "internal/par/a.go", Data: []byte(genGoMethods("par", "RealStore", 5, 3))},
		{Path: "internal/par/b.go", Data: []byte(genGoMethods("par", "MemStore", 5, 3))},
		// Unwired pkg (and one waived unwired pkg)
		{Path: "internal/orphan/o.go", Data: []byte("package orphan\nfunc O() {}\n")},
		{Path: "internal/waived/w.go", Data: []byte("package waived\nfunc W() {}\n")},
		// Forbidden import
		{Path: "internal/a/a.go", Data: []byte("package a\nimport \"example.com/app/internal/b\"\nfunc A() { b.B() }\n")},
		{Path: "internal/b/b.go", Data: []byte("package b\nfunc B() {}\n")},
	}

	wrep := analyze.EvaluateWindow(
		analyze.Analyze(baseFiles, cfg),
		analyze.Analyze(headFiles, cfg),
		analyze.WindowStats{BaseSHA: "1111111", HeadSHA: "2222222", Commits: 4, Since: "14d"},
		cfg,
	)

	if wrep.Since != "14d" {
		t.Fatalf("WindowReport.Since = %q, want 14d", wrep.Since)
	}
	for _, want := range []string{
		"window-file-creep",
		"window-cmd-creep",
		"god-type",
		"test-only-prod",
		"parallel-impl",
		"unwired-pkg",
		"forbid-import",
	} {
		if !hasRule(wrep.Violations, want) {
			t.Errorf("expected rule %q to fire, got %+v", want, wrep.Violations)
		}
	}
	for _, v := range wrep.Violations {
		if v.Rule == "unwired-pkg" && v.Target == "internal/waived" {
			t.Errorf("waived unwired-pkg leaked into violations: %+v", v)
		}
	}
}

func TestEvaluateWindowGodTypeGrowthSlack(t *testing.T) {
	cfg := config.Default()
	cfg.Caps.GodMethods = 5
	cfg.Slack.GodMethods = 5 // larger than window slack to prove window slack is used
	cfg.Window.GodMethods = 2

	base := []model.SourceFile{
		{Path: "go.mod", Data: []byte("module example.com/app\n")},
		{Path: "internal/god/god.go", Data: []byte(genGoMethods("god", "Hub", 10, 1))},
	}
	within := []model.SourceFile{
		{Path: "go.mod", Data: []byte("module example.com/app\n")},
		{Path: "internal/god/god.go", Data: []byte(genGoMethods("god", "Hub", 12, 1))},
	}
	over := []model.SourceFile{
		{Path: "go.mod", Data: []byte("module example.com/app\n")},
		{Path: "internal/god/god.go", Data: []byte(genGoMethods("god", "Hub", 13, 1))},
	}
	stats := analyze.WindowStats{BaseSHA: "1111111", HeadSHA: "2222222", Commits: 5}

	repWithin := analyze.EvaluateWindow(analyze.Analyze(base, cfg), analyze.Analyze(within, cfg), stats, cfg)
	if hasRule(repWithin.Violations, "god-type") {
		t.Errorf("growth +2 <= Window.GodMethods(2) should pass, got %+v", repWithin.Violations)
	}
	repOver := analyze.EvaluateWindow(analyze.Analyze(base, cfg), analyze.Analyze(over, cfg), stats, cfg)
	if !hasRule(repOver.Violations, "god-type") {
		t.Errorf("growth +3 > Window.GodMethods(2) should fire god-type, got %+v", repOver.Violations)
	}
}

func TestGateWindowPR_Scenarios(t *testing.T) {
	fileErr := func(target string, head int) model.Violation {
		return model.Violation{Rule: "window-file-creep", Target: target, Base: 100, Head: head}
	}
	bloatErr := model.Violation{Rule: "window-bloat-budget", Target: "window"}
	warn := model.Violation{Rule: "test-name", Severity: model.SeverityWarn, Target: "TestFoo"}

	cases := []struct {
		name      string
		baseWin   analyze.WindowReport
		headWin   analyze.WindowReport
		prAdded   int
		prDeleted int
		wantPass  bool
		wantErrs  int
		wantWarns int
		wantNote  string
	}{
		{
			name:    "green_to_green",
			baseWin: analyze.WindowReport{Added: 100, Deleted: 20, DelPct: 20},
			headWin: analyze.WindowReport{Added: 120, Deleted: 25, DelPct: 20, Violations: []model.Violation{warn}},
			prAdded: 20, prDeleted: 5,
			wantPass: true, wantErrs: 0, wantWarns: 1,
		},
		{
			name:    "green_to_red",
			baseWin: analyze.WindowReport{Added: 100, Deleted: 20, DelPct: 20},
			headWin: analyze.WindowReport{Added: 150, Deleted: 20, DelPct: 13, Violations: []model.Violation{fileErr("a.go", 500)}},
			prAdded: 50, prDeleted: 0,
			wantPass: false, wantErrs: 1,
		},
		{
			name:    "red_to_green_cleanup",
			baseWin: analyze.WindowReport{Added: 500, Deleted: 20, DelPct: 4, Violations: []model.Violation{fileErr("a.go", 500)}},
			headWin: analyze.WindowReport{Added: 500, Deleted: 120, DelPct: 24},
			prAdded: 0, prDeleted: 100,
			wantPass: true, wantErrs: 0,
		},
		{
			name:    "red_to_still_red_improved_target",
			baseWin: analyze.WindowReport{Added: 500, Deleted: 20, DelPct: 4, Violations: []model.Violation{fileErr("a.go", 500)}},
			headWin: analyze.WindowReport{Added: 520, Deleted: 30, DelPct: 5, Violations: []model.Violation{fileErr("a.go", 490), warn}},
			prAdded: 20, prDeleted: 10,
			wantPass: true, wantErrs: 0, wantWarns: 1,
			wantNote: "base window red, PR strictly improved breached target / net-negative prod LOC",
		},
		{
			name:    "red_to_still_red_net_negative",
			baseWin: analyze.WindowReport{Added: 500, Deleted: 20, DelPct: 4, Violations: []model.Violation{fileErr("a.go", 500)}},
			headWin: analyze.WindowReport{Added: 505, Deleted: 50, DelPct: 9, Violations: []model.Violation{fileErr("a.go", 500)}},
			prAdded: 5, prDeleted: 30,
			wantPass: true, wantErrs: 0,
			wantNote: "base window red, PR strictly improved breached target / net-negative prod LOC",
		},
		{
			name:    "red_to_still_red_feature_adds_prod",
			baseWin: analyze.WindowReport{Added: 500, Deleted: 20, DelPct: 4, Violations: []model.Violation{fileErr("a.go", 500)}},
			headWin: analyze.WindowReport{Added: 540, Deleted: 20, DelPct: 3, Violations: []model.Violation{fileErr("a.go", 500)}},
			prAdded: 40, prDeleted: 0,
			wantPass: false, wantErrs: 1,
		},
		{
			name:    "red_to_still_red_non_prod",
			baseWin: analyze.WindowReport{Added: 500, Deleted: 20, DelPct: 4, Violations: []model.Violation{fileErr("a.go", 500)}},
			headWin: analyze.WindowReport{Added: 500, Deleted: 20, DelPct: 4, Violations: []model.Violation{fileErr("a.go", 500), warn}},
			prAdded: 0, prDeleted: 0,
			wantPass: true, wantErrs: 0, wantWarns: 1,
			wantNote: "base window red, PR changes no prod code",
		},
		{
			name:    "red_to_worsened_file_creep",
			baseWin: analyze.WindowReport{Added: 500, Deleted: 20, DelPct: 4, Violations: []model.Violation{fileErr("a.go", 500)}},
			headWin: analyze.WindowReport{Added: 500, Deleted: 60, DelPct: 12, Violations: []model.Violation{fileErr("a.go", 510)}},
			prAdded: 10, prDeleted: 40,
			wantPass: false, wantErrs: 1,
		},
		{
			name:    "red_to_new_error_key",
			baseWin: analyze.WindowReport{Added: 500, Deleted: 20, DelPct: 4, Violations: []model.Violation{fileErr("a.go", 500)}},
			headWin: analyze.WindowReport{Added: 500, Deleted: 120, DelPct: 24, Violations: []model.Violation{fileErr("a.go", 480), fileErr("b.go", 460)}},
			prAdded: 10, prDeleted: 100,
			wantPass: false, wantErrs: 2,
		},
		{
			name:    "red_bloat_budget_worsened_del_pct",
			baseWin: analyze.WindowReport{Added: 1000, Deleted: 50, DelPct: 5, Violations: []model.Violation{bloatErr}},
			headWin: analyze.WindowReport{Added: 1050, Deleted: 40, DelPct: 3, Violations: []model.Violation{bloatErr}},
			prAdded: 50, prDeleted: 0,
			wantPass: false, wantErrs: 1,
		},
		{
			name:    "red_bloat_budget_improved",
			baseWin: analyze.WindowReport{Added: 1000, Deleted: 50, DelPct: 5, Violations: []model.Violation{bloatErr}},
			headWin: analyze.WindowReport{Added: 1000, Deleted: 80, DelPct: 8, Violations: []model.Violation{bloatErr}},
			prAdded: 0, prDeleted: 30,
			wantPass: true, wantErrs: 0,
			wantNote: "base window red, PR strictly improved breached target / net-negative prod LOC",
		},
		{
			name: "red_ref_drop_worsened",
			baseWin: analyze.WindowReport{
				Added: 500, Deleted: 20, DelPct: 4,
				Violations: []model.Violation{{Rule: "ref-drop", Target: "pkg.Store", Base: 10, Head: 1}},
			},
			headWin: analyze.WindowReport{
				Added: 500, Deleted: 60, DelPct: 12,
				Violations: []model.Violation{{Rule: "ref-drop", Target: "pkg.Store", Base: 10, Head: 0}},
			},
			prAdded: 0, prDeleted: 40,
			wantPass: false, wantErrs: 1,
		},
		{
			name: "red_ref_drop_improved",
			baseWin: analyze.WindowReport{
				Added: 500, Deleted: 20, DelPct: 4,
				Violations: []model.Violation{{Rule: "ref-drop", Target: "pkg.Store", Base: 10, Head: 0}},
			},
			headWin: analyze.WindowReport{
				Added: 520, Deleted: 20, DelPct: 3,
				Violations: []model.Violation{{Rule: "ref-drop", Target: "pkg.Store", Base: 10, Head: 1}},
			},
			prAdded: 20, prDeleted: 0,
			wantPass: true, wantErrs: 0,
			wantNote: "base window red, PR strictly improved breached target / net-negative prod LOC",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, pass := analyze.GateWindowPR(tc.baseWin, tc.headWin, tc.prAdded, tc.prDeleted)
			if pass != tc.wantPass {
				t.Fatalf("pass = %v, want %v (note=%q, viols=%+v)", pass, tc.wantPass, got.PRNote, got.Violations)
			}
			errs, warns := model.CountBySeverity(got.Violations)
			if errs != tc.wantErrs || warns != tc.wantWarns {
				t.Fatalf("errors=%d warnings=%d, want errors=%d warnings=%d", errs, warns, tc.wantErrs, tc.wantWarns)
			}
			if got.PRNote != tc.wantNote {
				t.Fatalf("PRNote = %q, want %q", got.PRNote, tc.wantNote)
			}
		})
	}
}
