package analyze

import (
	"testing"

	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
)

func TestHistory_ChurnHotspot(t *testing.T) {
	cfg := config.Default()
	cfg.Quality.HotspotMinChurn = 8
	cfg.Quality.HotspotMinCognitive = 20
	cfg.Quality.SetRuleMode("churn-hotspot", "error")
	cfg.Quality.SetRuleMode("temp-spike", "off")
	cfg.Quality.SetRuleMode("temporal-coupling", "off")

	head := model.Report{
		FileLOC: map[string]int{
			"internal/a/hot.go":  200,
			"internal/a/calm.go": 200,
			"web/big.ts":         450,
			"web/small.ts":       120,
		},
		FuncMetrics: []model.FuncMetric{
			{File: "internal/a/hot.go", Name: "Loop", Cognitive: 22},
			{File: "internal/a/calm.go", Name: "Tiny", Cognitive: 5},
		},
	}
	hist := HistoryInput{
		FileTouches: map[string]int{
			"internal/a/hot.go":  9,
			"internal/a/calm.go": 12,
			"web/big.ts":         8,
			"web/small.ts":       10,
		},
		ChangedFiles: map[string]bool{
			"internal/a/hot.go":  true,
			"internal/a/calm.go": true,
			"web/big.ts":         true,
			"web/small.ts":       true,
		},
	}

	viols := EvaluateHistory(head, hist, cfg)
	if len(viols) != 2 {
		t.Fatalf("got %d violations, want 2: %+v", len(viols), viols)
	}
	if viols[0].Target != "internal/a/hot.go" || viols[1].Target != "web/big.ts" {
		t.Fatalf("unexpected targets: %+v", viols)
	}
}

func TestHistory_TempSpike(t *testing.T) {
	cfg := config.Default()
	cfg.Quality.SetRuleMode("churn-hotspot", "off")
	cfg.Quality.SetRuleMode("temp-spike", "error")
	cfg.Quality.SetRuleMode("temporal-coupling", "off")
	cfg.Quality.TempSpikeRecent = 10
	cfg.Quality.TempSpikeMinRecent = 4

	head := model.Report{
		FileLOC: map[string]int{
			"pkg/old.go": 100,
			"pkg/new.go": 100,
			"pkg/act.go": 100,
		},
	}
	hist := HistoryInput{
		PriorCommits: 10,
		PreRecentFiles: map[string]bool{
			"pkg/old.go": true,
			"pkg/act.go": true,
		},
		PriorTouches: map[string]int{
			"pkg/old.go": 1,
			"pkg/act.go": 3,
		},
		RecentTouches: map[string]int{
			"pkg/old.go": 4,
			"pkg/new.go": 6,
			"pkg/act.go": 5,
		},
		ChangedFiles: map[string]bool{
			"pkg/old.go": true,
			"pkg/new.go": true,
			"pkg/act.go": true,
		},
	}

	viols := EvaluateHistory(head, hist, cfg)
	if len(viols) != 1 || viols[0].Rule != "temp-spike" || viols[0].Target != "pkg/old.go" {
		t.Fatalf("got %+v, want only pkg/old.go temp-spike", viols)
	}
}

func TestHistory_TemporalCoupling(t *testing.T) {
	cfg := config.Default()
	cfg.Quality.SetRuleMode("churn-hotspot", "off")
	cfg.Quality.SetRuleMode("temp-spike", "off")
	cfg.Quality.SetRuleMode("temporal-coupling", "error")
	cfg.Quality.CouplingMinCommits = 5
	cfg.Quality.CouplingMinPct = 60

	head := model.Report{
		FileLOC: map[string]int{
			"pkg/a/one.go": 50,
			"pkg/b/two.go": 50,
			"pkg/a/sib.go": 50,
			"pkg/c/imp.go": 50,
			"pkg/d/dst.go": 50,
		},
		DirImportEdges: map[string]map[string]bool{
			"pkg/c": {"pkg/d": true},
		},
	}
	hist := HistoryInput{
		FileTouches: map[string]int{
			"pkg/a/one.go": 6,
			"pkg/b/two.go": 6,
			"pkg/a/sib.go": 6,
			"pkg/c/imp.go": 6,
			"pkg/d/dst.go": 6,
		},
		CoChanges: map[FilePair]int{
			{A: "pkg/a/one.go", B: "pkg/b/two.go"}: 5,
			{A: "pkg/a/one.go", B: "pkg/a/sib.go"}: 5,
			{A: "pkg/c/imp.go", B: "pkg/d/dst.go"}: 5,
		},
		ChangedFiles: map[string]bool{"pkg/a/one.go": true, "pkg/c/imp.go": true},
	}

	viols := EvaluateHistory(head, hist, cfg)
	if len(viols) != 1 || viols[0].Target != "pkg/a/one.go<->pkg/b/two.go" {
		t.Fatalf("got %+v, want only pkg/a/one.go<->pkg/b/two.go", viols)
	}
}

func TestRefDelta_DropAndExplosion(t *testing.T) {
	cfg := config.Default()
	cfg.Quality.SetRuleMode("ref-drop", "error")
	cfg.Quality.SetRuleMode("ref-explosion", "error")
	cfg.Quality.RefDropMinBase = 8
	cfg.Quality.RefExplosionMin = 12

	base := model.Report{
		TypeRefs: map[string]model.TypeRefStat{
			"pkg.Kept":    {Key: "pkg.Kept", Name: "Kept", File: "pkg/kept.go", ProdRefs: 9},
			"pkg.Deleted": {Key: "pkg.Deleted", Name: "Deleted", File: "pkg/del.go", ProdRefs: 10},
		},
		FileRefs: map[string]int{
			"pkg/kept.go":  9,
			"pkg/other.go": 8,
			"pkg/del.go":   10,
		},
	}
	head := model.Report{
		TypeRefs: map[string]model.TypeRefStat{
			"pkg.Kept": {Key: "pkg.Kept", Name: "Kept", File: "pkg/kept.go", ProdRefs: 1},
			"pkg.Hub":  {Key: "pkg.Hub", Name: "Hub", File: "pkg/hub.go", ProdRefs: 14},
		},
		FileRefs: map[string]int{
			"pkg/kept.go":  0,
			"pkg/other.go": 1,
			"pkg/hub.go":   14,
			"pkg/new.go":   12,
		},
	}

	viols := refDeltaDiffViolations(base, head, cfg)
	want := map[string]string{
		"ref-drop:pkg.Kept":        "error",
		"ref-drop:pkg/other.go":    "error",
		"ref-explosion:pkg.Hub":    "error",
		"ref-explosion:pkg/new.go": "error",
	}
	if len(viols) != len(want) {
		t.Fatalf("got %d violations, want %d: %+v", len(viols), len(want), viols)
	}
	for _, v := range viols {
		key := v.Rule + ":" + v.Target
		if want[key] != v.Severity {
			t.Fatalf("unexpected violation %+v", v)
		}
	}
}

func TestHistory_ModesAndWaivers(t *testing.T) {
	head := model.Report{
		FileLOC:     map[string]int{"pkg/hot.go": 100},
		FuncMetrics: []model.FuncMetric{{File: "pkg/hot.go", Name: "Fn", Cognitive: 25}},
	}
	hist := HistoryInput{
		FileTouches:  map[string]int{"pkg/hot.go": 10},
		ChangedFiles: map[string]bool{},
	}

	cases := []struct {
		name      string
		mode      string
		changed   map[string]bool
		waived    bool
		wantCount int
		wantSev   string
	}{
		{name: "empty_scope", mode: "error", changed: map[string]bool{}, wantCount: 0},
		{name: "off_mode", mode: "off", changed: nil, wantCount: 0},
		{name: "error_mode", mode: "error", changed: nil, wantCount: 1, wantSev: "error"},
		{name: "waived", mode: "error", changed: nil, waived: true, wantCount: 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.Default()
			cfg.Quality.SetRuleMode("churn-hotspot", tc.mode)
			cfg.Quality.SetRuleMode("temp-spike", "off")
			cfg.Quality.SetRuleMode("temporal-coupling", "off")
			if tc.waived {
				cfg.Waivers = []config.Waiver{{Rule: "churn-hotspot", Target: "pkg/hot.go", Reason: "planned split"}}
			}
			hist.ChangedFiles = tc.changed
			viols := EvaluateHistory(head, hist, cfg)
			if len(viols) != tc.wantCount {
				t.Fatalf("got %d violations, want %d: %+v", len(viols), tc.wantCount, viols)
			}
			if tc.wantCount > 0 && viols[0].Severity != tc.wantSev {
				t.Fatalf("got severity %q, want %q", viols[0].Severity, tc.wantSev)
			}
		})
	}
}

func TestAnalyze_RefFactsScriptAndGo(t *testing.T) {
	files := []model.SourceFile{
		{Path: "go.mod", Data: []byte("module example.com/demo\n\ngo 1.22\n")},
		{Path: "internal/b/b.go", Data: []byte("package b\ntype Store struct{}\nfunc (Store) Get() {}\n")},
		{Path: "internal/a/a.go", Data: []byte("package a\nimport \"example.com/demo/internal/b\"\nfunc Use() { var _ b.Store }\n")},
		{Path: "web/lib.ts", Data: []byte("export class Client { fetch() {} }\n")},
		{Path: "web/app.ts", Data: []byte("import { Client } from './lib'\nexport const c = new Client()\n")},
	}
	rep := Analyze(files, config.Default())

	if rep.TypeRefs["example.com/demo/internal/b.Store"].ProdRefs != 1 {
		t.Fatalf("unexpected Go TypeRefs: %+v", rep.TypeRefs)
	}
	if rep.FileRefs["internal/b/b.go"] != 1 {
		t.Fatalf("unexpected Go FileRefs: %+v", rep.FileRefs)
	}
	if !rep.DirImportEdges["internal/a"]["internal/b"] {
		t.Fatalf("missing DirImportEdges: %+v", rep.DirImportEdges)
	}
	if rep.FileRefs["web/lib.ts"] != 1 || !rep.FileCodeEdges["web/app.ts"]["web/lib.ts"] {
		t.Fatalf("unexpected TS ref facts: refs=%+v edges=%+v", rep.FileRefs, rep.FileCodeEdges)
	}
}

func TestAnalyze_RootAndMethodRefs(t *testing.T) {
	files := []model.SourceFile{
		{Path: "go.mod", Data: []byte("module example.com/rootdemo\n\ngo 1.22\n")},
		{Path: "lib.go", Data: []byte("package rootdemo\ntype Store struct{}\n")},
		{Path: "routine_delete.go", Data: []byte("package rootdemo\nfunc (s *Store) Delete() {}\n")},
		{Path: "cmd/app/main.go", Data: []byte("package main\nimport \"example.com/rootdemo\"\nfunc main() { var s rootdemo.Store; s.Delete() }\n")},
		{Path: "index.ts", Data: []byte("export const root = 1\n")},
		{Path: "app/use.ts", Data: []byte("import { root } from '../'\nexport const v = root\n")},
	}
	rep := Analyze(files, config.Default())

	if !rep.DirImportEdges["cmd/app"]["."] {
		t.Fatalf("missing root Go DirImportEdges: %+v", rep.DirImportEdges)
	}
	if rep.FileRefs["lib.go"] != 2 {
		t.Fatalf("lib.go FileRefs = %d, want 2 (routine_delete.go + cmd/app/main.go)", rep.FileRefs["lib.go"])
	}
	if rep.FileRefs["routine_delete.go"] != 0 {
		t.Fatalf("routine_delete.go FileRefs = %d, want 0 (method receiver must not credit file)", rep.FileRefs["routine_delete.go"])
	}
	if !rep.FileCodeEdges["lib.go"]["routine_delete.go"] {
		t.Fatalf("expected PkgFileGraph edge between lib.go and routine_delete.go: %+v", rep.FileCodeEdges)
	}
	if rep.FileRefs["index.ts"] != 1 || !rep.FileCodeEdges["app/use.ts"]["index.ts"] {
		t.Fatalf("root index.ts ref failed: refs=%+v edges=%+v", rep.FileRefs, rep.FileCodeEdges)
	}
}
