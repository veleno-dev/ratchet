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
