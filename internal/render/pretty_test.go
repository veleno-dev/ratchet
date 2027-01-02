package render

import (
	"bytes"
	"strings"
	"testing"

	"github.com/veleno-dev/ratchet/internal/analyze"
	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
)

func TestPretty_DiagnosticLayout(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	t.Setenv("COLUMNS", "92")
	files := []model.SourceFile{
		{
			Path: "internal/analyze/analyze.go",
			Data: []byte("package analyze\n\nfunc Analyze(x int) int {\n\tif x > 0 {\n\t\treturn x\n\t}\n\treturn 0\n}\n"),
		},
		{
			Path: "internal/analyze/quality.go",
			Data: []byte("package analyze\n\nfunc (e *em) add(a, b, c, d, f, g int) {}\n"),
		},
		{
			Path: "internal/analyze/window_test.go",
			Data: []byte("package analyze\n\nfunc TestVeryLongVerboseTestNameWithoutSplits(t *testing.T) {}\n"),
		},
		{
			Path: "cmd/ratchet/main.go",
			Data: []byte("package main\n\nfunc dup() {\n\ta := 1\n\tb := 2\n}\n"),
		},
	}
	viols := []model.Violation{
		{Rule: "func-complexity", Severity: model.SeverityError, Target: "internal/analyze/analyze.go:Analyze", File: "internal/analyze/analyze.go", Line: 3, Head: 22, Message: "Analyze has cognitive complexity 22 (max 18)"},
		{Rule: "func-params", Severity: model.SeverityError, Target: "internal/analyze/quality.go:add", File: "internal/analyze/quality.go", Line: 3, Head: 6, Message: "add has 6 parameters (max 5)"},
		{Rule: "test-name", Severity: model.SeverityError, Target: "internal/analyze/window_test.go:TestVeryLongVerboseTestNameWithoutSplits", File: "internal/analyze/window_test.go", Line: 3, Message: "test name TestVeryLongVerboseTestNameWithoutSplits is too verbose (6-word run (max 5))"},
		{Rule: "file-import-weight", Severity: model.SeverityError, Target: "internal/lang/go_clones.go", File: "internal/lang/go_clones.go", Head: 43, Message: "internal/lang/go_clones.go uses 43 distinct imported symbols (max 40)"},
		{Rule: "ast-clone", Severity: model.SeverityWarn, File: "cmd/ratchet/main.go", Line: 4, Message: "structural AST clone (12 lines) matches cmd/ratchet/main.go:1"},
	}

	var buf bytes.Buffer
	if err := Scan(&buf, ScanInput{Format: "pretty", Label: ".", Violations: viols, Files: files, Config: config.Default()}); err != nil {
		t.Fatalf("Scan pretty: %v", err)
	}
	out := buf.String()
	for _, want := range []string{
		`FAIL  internal/analyze/analyze.go:3: function "Analyze" is complex  [func-complexity]`,
		"3 | func Analyze(x int) int {",
		"|      ^^^^^^^",
		"4 |   if x > 0 {",
		`FAIL  internal/analyze/quality.go:3: function "add" has excess parameters  [func-params]`,
		"|                 ^^^^^^^^^^^^^^^^^^^^^^",
		"FAIL  internal/analyze/window_test.go:3: verbose test name  [test-name]",
		"TestVeryLongVerboseTestNameWithoutSplits",
		"FAIL  internal/lang/go_clones.go: excess imported symbols  [file-import-weight]",
		"WARN  cmd/ratchet/main.go:4: duplicate block matches :1  [ast-clone]",
		"FAIL  4 errors, 1 warning in 5 files",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("pretty scan missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "too ") {
		t.Errorf("pretty scan must avoid 'too X' hedging:\n%s", out)
	}
	if strings.Index(out, "internal/analyze/analyze.go") > strings.Index(out, "cmd/ratchet/main.go") {
		t.Errorf("errors must appear before warnings:\n%s", out)
	}
}

func TestPretty_SummaryScorecard(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	viols := []model.Violation{
		{Rule: "func-complexity", Severity: model.SeverityError, Target: "internal/lang/go.go:ExtractGo", File: "internal/lang/go.go", Line: 107, Head: 216, Message: "ExtractGo has cognitive complexity 216 (max 18)"},
		{Rule: "func-complexity", Severity: model.SeverityError, Target: "internal/analyze/diff.go:Diff", File: "internal/analyze/diff.go", Line: 85, Head: 47, Message: "Diff has cognitive complexity 47 (max 18)"},
		{Rule: "func-params", Severity: model.SeverityError, Target: "internal/analyze/quality.go:add", File: "internal/analyze/quality.go", Line: 280, Head: 8, Message: "add has 8 parameters (max 5)"},
		{Rule: "test-name", Severity: model.SeverityError, File: "a_test.go", Line: 10, Message: "test name X is too verbose"},
		{Rule: "test-name", Severity: model.SeverityError, File: "b_test.go", Line: 20, Message: "test name Y is too verbose"},
		{Rule: "pkg-island", Severity: model.SeverityError, Target: "internal/analyze", Message: "internal/analyze has 2 islands"},
	}

	var buf bytes.Buffer
	if err := Scan(&buf, ScanInput{Format: "summary", Label: ".", Violations: viols, Config: config.Default()}); err != nil {
		t.Fatalf("Scan summary: %v", err)
	}
	out := buf.String()
	for _, want := range []string{
		"FAIL  6 errors · 0 warnings",
		"2  func-complexity",
		"worst: ExtractGo (216/18)",
		"2  test-name",
		"2 files",
		"1  func-params",
		"add (8/5)",
		"1  pkg-island",
		"internal/analyze",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("summary missing %q:\n%s", want, out)
		}
	}
}

func TestPretty_ColorNoColorAndPlain(t *testing.T) {
	viols := []model.Violation{
		{Rule: "code-golf", Severity: model.SeverityError, File: "a.go", Line: 3, Message: "bad name"},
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
	t.Setenv("COLUMNS", "92")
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
	if !strings.Contains(diffBuf.String(), "PASS  0 errors") || !strings.Contains(diffBuf.String(), "origin/main → WORKTREE") {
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
	if err := Window(&winBuf, WindowInput{Format: "pretty", Report: wrep}); err != nil {
		t.Fatalf("Window pretty: %v", err)
	}
	if !strings.Contains(winBuf.String(), "PASS  0 errors") || !strings.Contains(winBuf.String(), "last 10 merges") {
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
