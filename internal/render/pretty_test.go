package render

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/veleno-dev/ratchet/internal/analyze"
	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
)

func TestPretty_ScanGroupedAndWidthBounded(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	t.Setenv("COLUMNS", "86")
	rep := model.Report{
		FileCount:     12,
		ProdLOC:       1540,
		TestLOC:       320,
		AllDirs:       []string{"cmd", "internal/a"},
		ProdLOCByLang: map[model.Lang]int{model.LangGo: 1540},
		FuncTail:      model.FuncTailStats{Count: 40, P50: 14, P95: 38, P99: 62, Max: 88},
	}
	viols := []model.Violation{
		{Rule: "func-complexity", Severity: model.SeverityWarn, Target: "internal/a/a.go:Small", File: "internal/a/a.go", Line: 10, Head: 22, Message: "Small has cognitive complexity 22 (max 18)"},
		{Rule: "func-complexity", Severity: model.SeverityWarn, Target: "internal/a/a.go:Huge", File: "internal/a/a.go", Line: 40, Head: 95, Message: "Huge has cognitive complexity 95 (max 18)"},
		{Rule: "func-params", Severity: model.SeverityWarn, Target: "internal/a/a.go:Many", File: "internal/a/a.go", Line: 60, Head: 8, Message: "Many has 8 parameters (max 5)"},
		{Rule: "file-import-weight", Severity: model.SeverityWarn, Target: "internal/a/a.go", File: "internal/a/a.go", Head: 45, Message: "internal/a/a.go uses 45 distinct imported symbols (max 40)"},
		{Rule: "test-name", Severity: model.SeverityWarn, Target: "internal/a/a_test.go:TestOne", File: "internal/a/a_test.go", Line: 12, Message: "test name TestOneVeryLongName is too verbose (6-word run)"},
		{Rule: "test-name", Severity: model.SeverityWarn, Target: "internal/a/a_test.go:TestTwo", File: "internal/a/a_test.go", Line: 34, Message: "test name TestTwoVeryLongName is too verbose (6-word run)"},
		{Rule: "pkg-island", Severity: model.SeverityWarn, Target: "internal/analyze", Message: "internal/analyze has 2 islands"},
		{Rule: "code-golf", Severity: model.SeverityError, File: "internal/a/b.go", Line: 5, Message: "internal/a/b.go:5: vowelless name bcfg", Fix: "Rename bcfg."},
	}

	var buf bytes.Buffer
	if err := Scan(&buf, ScanInput{Format: "pretty", Label: ".", Report: rep, Violations: viols, Config: config.Default()}); err != nil {
		t.Fatalf("Scan pretty: %v", err)
	}
	out := buf.String()
	for _, want := range []string{
		"ratchet scan · .",
		"Errors (1)",
		"✗ code-golf (1)",
		"Warnings (7)",
		"Complexity & Size (3)",
		"func-complexity (2)  cognitive complexity, max 18",
		"95/18  Huge",
		"8 params  Many",
		"45/40 imports",
		"Structure & Coupling (2)",
		"Naming & Style (2)",
		"×2  lines 12, 34",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("pretty scan missing %q:\n%s", want, out)
		}
	}
	if strings.Index(out, "95/18  Huge") > strings.Index(out, "22/18  Small") {
		t.Errorf("expected worst-first ordering (95 before 22):\n%s", out)
	}
	if strings.Index(out, "Errors (1)") > strings.Index(out, "Complexity & Size") {
		t.Errorf("errors must render before warning categories:\n%s", out)
	}
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if utf8.RuneCountInString(line) > 86 {
			t.Errorf("line exceeds 86 cols (%d): %q", utf8.RuneCountInString(line), line)
		}
	}
}

func TestPretty_ColorNoColorAndPlain(t *testing.T) {
	viols := []model.Violation{
		{Rule: "code-golf", Severity: model.SeverityWarn, File: "a.go", Line: 3, Message: "bad name"},
	}

	t.Setenv("NO_COLOR", "")
	var colorBuf bytes.Buffer
	if err := Scan(&colorBuf, ScanInput{Format: "pretty", Label: ".", Violations: viols, Config: config.Default()}); err != nil {
		t.Fatalf("Scan pretty color: %v", err)
	}
	if !strings.Contains(colorBuf.String(), "\x1b[") {
		t.Errorf("expected ANSI codes in pretty output:\n%s", colorBuf.String())
	}

	t.Setenv("NO_COLOR", "1")
	var noColorBuf bytes.Buffer
	if err := Scan(&noColorBuf, ScanInput{Format: "pretty", Label: ".", Violations: viols, Config: config.Default()}); err != nil {
		t.Fatalf("Scan pretty NO_COLOR: %v", err)
	}
	if strings.Contains(noColorBuf.String(), "\x1b[") {
		t.Errorf("NO_COLOR=1 must suppress ANSI escapes:\n%s", noColorBuf.String())
	}

	var plainBuf bytes.Buffer
	if err := Scan(&plainBuf, ScanInput{Format: "plain", Label: ".", Violations: viols, Config: config.Default()}); err != nil {
		t.Fatalf("Scan plain: %v", err)
	}
	if strings.Contains(plainBuf.String(), "\x1b[") || !strings.Contains(plainBuf.String(), "== ratchet scan: . ==") {
		t.Errorf("plain format must render raw text:\n%s", plainBuf.String())
	}
}

func TestPretty_DiffWindowReplay(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	t.Setenv("COLUMNS", "86")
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
	if !strings.Contains(diffBuf.String(), "ratchet diff · origin/main → WORKTREE") || !strings.Contains(diffBuf.String(), "✓ No violations") {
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
	if !strings.Contains(winBuf.String(), "ratchet window · last 10 merges") || !strings.Contains(winBuf.String(), "PASS") {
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
	if !strings.Contains(repBuf.String(), "ratchet replay · ratchet") || !strings.Contains(repBuf.String(), "ALERT") {
		t.Errorf("unexpected replay pretty:\n%s", repBuf.String())
	}
}

func TestPretty_CollapseAllAndNarrowWidth(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	t.Setenv("COLUMNS", "64")
	var viols []model.Violation
	for i := 1; i <= 8; i++ {
		viols = append(viols, model.Violation{
			Rule:     "func-complexity",
			Severity: model.SeverityWarn,
			Target:   "internal/a/file.go:Fn",
			File:     "internal/a/file.go",
			Line:     i * 10,
			Head:     18 + i,
			Message:  "Fn has cognitive complexity 25 (max 18)",
			Fix:      "Flatten Fn.",
		})
	}

	var compact bytes.Buffer
	if err := Scan(&compact, ScanInput{Format: "pretty", Label: ".", Violations: viols, Config: config.Default(), FailOnWarn: true}); err != nil {
		t.Fatalf("Scan compact: %v", err)
	}
	if !strings.Contains(compact.String(), "… +3 more") || !strings.Contains(compact.String(), "Tip: --all") {
		t.Fatalf("expected preview collapse in compact scan:\n%s", compact.String())
	}
	for _, line := range strings.Split(strings.TrimRight(compact.String(), "\n"), "\n") {
		if utf8.RuneCountInString(line) > 64 {
			t.Errorf("narrow scan line exceeds 64 cols (%d): %q", utf8.RuneCountInString(line), line)
		}
	}

	var expanded bytes.Buffer
	if err := Scan(&expanded, ScanInput{Format: "pretty", Label: ".", Violations: viols, Config: config.Default(), ShowAll: true}); err != nil {
		t.Fatalf("Scan ShowAll: %v", err)
	}
	if strings.Contains(expanded.String(), "… +3 more") {
		t.Fatalf("ShowAll must expand all items:\n%s", expanded.String())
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
