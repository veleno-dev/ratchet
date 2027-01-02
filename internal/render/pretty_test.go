package render

import (
	"bytes"
	"strings"
	"testing"

	"github.com/veleno-dev/ratchet/internal/analyze"
	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
)

func TestPretty_ScanFormattingAndColor(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	rep := model.Report{
		FileCount:     12,
		ProdLOC:       1540,
		TestLOC:       320,
		AllDirs:       []string{"cmd", "internal/a"},
		ProdLOCByLang: map[model.Lang]int{model.LangGo: 1540},
		FuncTail:      model.FuncTailStats{Count: 40, P50: 14, P95: 38, P99: 62, Max: 88},
	}
	viols := []model.Violation{
		{Rule: "func-complexity", Severity: model.SeverityWarn, File: "internal/a/a.go", Line: 10, Message: "internal/a/a.go:10: Foo complexity 22 (max 18)", Fix: "Flatten Foo."},
		{Rule: "pkg-island", Severity: model.SeverityWarn, Target: "internal/analyze", Message: "internal/analyze has 2 islands"},
		{Rule: "code-golf", Severity: model.SeverityError, File: "internal/a/b.go", Line: 5, Message: "internal/a/b.go:5: vowelless name bcfg", Fix: "Rename bcfg."},
	}

	var buf bytes.Buffer
	if err := Scan(&buf, ScanInput{Format: "pretty", Label: ".", Report: rep, Violations: viols, Config: config.Default()}); err != nil {
		t.Fatalf("Scan pretty: %v", err)
	}
	out := buf.String()
	for _, want := range []string{
		"\x1b[",
		"Scanning .",
		"1,540 prod LOC",
		"✗ fail",
		"! warn",
		"internal/analyze",
		"└─ fix: Rename bcfg.",
		"Summary:",
		"code-golf ×1",
		"func-complexity ×1",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("pretty scan missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "└─ fix: Flatten Foo.") {
		t.Errorf("non-blocking scan warn should omit repetitive fix line:\n%s", out)
	}
	if strings.Contains(out, "internal/a/a.go:10: Foo") {
		t.Errorf("duplicate file:line prefix should be trimmed from detail:\n%s", out)
	}
	if strings.Index(out, "✗ fail") > strings.Index(out, "! warn") {
		t.Errorf("errors must render before warnings:\n%s", out)
	}
}

func TestPretty_NoColorAndPlainFallback(t *testing.T) {
	viols := []model.Violation{
		{Rule: "code-golf", Severity: model.SeverityWarn, File: "a.go", Line: 3, Message: "bad name"},
	}

	t.Setenv("NO_COLOR", "1")
	var noColorBuf bytes.Buffer
	if err := Scan(&noColorBuf, ScanInput{Format: "pretty", Label: ".", Violations: viols, Config: config.Default()}); err != nil {
		t.Fatalf("Scan pretty NO_COLOR: %v", err)
	}
	if strings.Contains(noColorBuf.String(), "\x1b[") {
		t.Errorf("NO_COLOR=1 must suppress ANSI escapes:\n%s", noColorBuf.String())
	}
	if !strings.Contains(noColorBuf.String(), "Summary:") {
		t.Errorf("NO_COLOR=1 should keep pretty layout:\n%s", noColorBuf.String())
	}

	t.Setenv("NO_COLOR", "")
	var plainBuf bytes.Buffer
	if err := Scan(&plainBuf, ScanInput{Format: "plain", Label: ".", Violations: viols, Config: config.Default()}); err != nil {
		t.Fatalf("Scan plain: %v", err)
	}
	if strings.Contains(plainBuf.String(), "\x1b[") || !strings.Contains(plainBuf.String(), "== ratchet scan: . ==") {
		t.Errorf("plain format must render raw text:\n%s", plainBuf.String())
	}
}

func TestPretty_DiffWindowReplay(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	var diffBuf bytes.Buffer
	err := Diff(&diffBuf, DiffInput{
		Format:     "pretty",
		BaseRef:    "origin/main",
		HeadRef:    "WORKTREE",
		BaseReport: model.Report{ProdLOC: 1000, AllDirs: []string{"a"}},
		HeadReport: model.Report{ProdLOC: 950, AllDirs: []string{"a"}},
	})
	if err != nil {
		t.Fatalf("Diff pretty: %v", err)
	}
	if !strings.Contains(diffBuf.String(), "Diffing origin/main → WORKTREE") || !strings.Contains(diffBuf.String(), "✓ no violations") {
		t.Errorf("unexpected diff pretty:\n%s", diffBuf.String())
	}

	var winBuf bytes.Buffer
	wrep := analyze.WindowReport{
		BaseSHA:     "aaa1111",
		HeadSHA:     "bbb2222",
		Commits:     10,
		ProdLOCBase: 1000,
		ProdLOCHead: 1200,
		Added:       300,
		Deleted:     100,
		DelPct:      33,
	}
	if err := Window(&winBuf, "pretty", wrep, false); err != nil {
		t.Fatalf("Window pretty: %v", err)
	}
	if !strings.Contains(winBuf.String(), "Window  last 10 merges") || !strings.Contains(winBuf.String(), "Summary:") {
		t.Errorf("unexpected window pretty:\n%s", winBuf.String())
	}

	var repBuf bytes.Buffer
	res := ReplayResult{
		Repo:         "ratchet",
		Check:        "window",
		TotalAdded:   500,
		TotalDeleted: 200,
		TotalDelPct:  40,
		Points: []ReplayPoint{
			{Index: 0, Date: "2027-01-01", SHA: "abc1234", ProdLOC: 1000, Dirs: 5, Status: "OK"},
			{Index: 1, Date: "2027-01-02", SHA: "def5678", ProdLOC: 1300, Dirs: 6, Added: 500, Deleted: 200, DelPct: 40, Status: "ALERT", AlertRules: map[string]int{"window-file-creep": 1}},
		},
		AlertCheckpoints: 1,
		WindowRuleCounts: map[string]int{"window-file-creep": 1},
	}
	if err := Replay(&repBuf, "pretty", res); err != nil {
		t.Fatalf("Replay pretty: %v", err)
	}
	if !strings.Contains(repBuf.String(), "Replay  ratchet") || !strings.Contains(repBuf.String(), "ALERT") {
		t.Errorf("unexpected replay pretty (expected ALERT for alerted checkpoints):\n%s", repBuf.String())
	}
}

func TestFormatInt_Separators(t *testing.T) {
	cases := []struct {
		in   int
		want string
	}{
		{0, "0"},
		{42, "42"},
		{999, "999"},
		{1000, "1,000"},
		{15775, "15,775"},
		{-15775, "-15,775"},
	}
	for _, tc := range cases {
		if got := formatInt(tc.in); got != tc.want {
			t.Errorf("formatInt(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
