package render

import "testing"

func TestBuildWaterfallData_SparseFileStream(t *testing.T) {
	res := ReplayResult{
		Repo: "demo",
		Points: []ReplayPoint{
			{
				Index:   1,
				Date:    "2027-01-01",
				SHA:     "aaa1111",
				Subject: "init",
				ProdLOC: 100,
				Errors:  1,
				FileLOC: map[string]int{"cmd/main.go": 20, "internal/a/a.go": 80},
			},
			{
				Index:     2,
				Date:      "2027-01-02",
				SHA:       "bbb2222",
				Subject:   "add b and trim a",
				ProdLOC:   130,
				NetLOC:    30,
				Added:     60,
				Deleted:   30,
				Errors:    0,
				FileLOC:   map[string]int{"cmd/main.go": 20, "internal/a/a.go": 50, "internal/b/b.go": 60},
				FileDelta: map[string][2]int{"internal/a/a.go": {0, 30}, "internal/b/b.go": {60, 0}},
			},
		},
	}

	got := BuildWaterfallData(res)
	if len(got.Files) != 3 {
		t.Fatalf("want 3 tree-ordered files, got %d", len(got.Files))
	}
	if got.Files[0].Path != "cmd/main.go" || got.Files[1].Path != "internal/a/a.go" || got.Files[2].Path != "internal/b/b.go" {
		t.Fatalf("unexpected tree order: %+v", got.Files)
	}
	if len(got.Init) != 2 || got.Init[0] != [2]int{0, 20} || got.Init[1] != [2]int{1, 80} {
		t.Fatalf("unexpected init LOC: %+v", got.Init)
	}
	if len(got.Rows) != 2 || got.Rows[1].Subject != "add b and trim a" {
		t.Fatalf("unexpected rows: %+v", got.Rows)
	}
	if len(got.Rows[1].Changes) != 2 {
		t.Fatalf("want 2 sparse changes on row 1, got %+v", got.Rows[1].Changes)
	}
	if got.Rows[1].Changes[0] != [4]int{1, 50, 0, 30} || got.Rows[1].Changes[1] != [4]int{2, 60, 60, 0} {
		t.Fatalf("unexpected changes: %+v", got.Rows[1].Changes)
	}
	if got.Files[1].TotalDel != 30 || got.Files[2].TotalAdd != 60 || got.Files[1].PeakLOC != 80 {
		t.Fatalf("unexpected file stats: %+v", got.Files)
	}
}
