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
	viols := []model.Violation{
		{Rule: "func-complexity", Severity: model.SeverityError, Target: "internal/analyze/analyze.go:Analyze", File: "internal/analyze/analyze.go", Line: 3, Head: 22, Message: "Analyze has cognitive complexity 22 (max 18)"},
		{Rule: "func-params", Severity: model.SeverityError, Target: "internal/analyze/quality.go:add", File: "internal/analyze/quality.go", Line: 3, Head: 6, Message: "add has 6 parameters (max 5)"},
		{Rule: "test-name", Severity: model.SeverityError, Target: "internal/analyze/window_test.go:TestVeryLongVerboseTestNameWithoutSplits", File: "internal/analyze/window_test.go", Line: 3, Message: "test name TestVeryLongVerboseTestNameWithoutSplits is too verbose (6-word run (max 5))"},
		{Rule: "file-import-weight", Severity: model.SeverityError, Target: "internal/lang/go_clones.go", File: "internal/lang/go_clones.go", Head: 43, Message: "internal/lang/go_clones.go uses 43 distinct imported symbols (max 40)"},
		{Rule: "ast-clone", Severity: model.SeverityError, File: "cmd/ratchet/main.go", Line: 4, Message: "structural AST clone (12 lines) matches cmd/ratchet/main.go:1"},
	}

	var buf bytes.Buffer
	if err := Scan(&buf, ScanInput{Format: "pretty", Label: ".", Violations: viols, Config: config.Default()}); err != nil {
		t.Fatalf("Scan pretty: %v", err)
	}
	out := buf.String()
	for _, want := range []string{
		`FAIL  internal/analyze/analyze.go:3: function "Analyze" is complex  [func-complexity]`,
		`FAIL  internal/analyze/quality.go:3: function "add" has excess parameters  [func-params]`,
		"FAIL  internal/analyze/window_test.go:3: verbose test name  [test-name]",
		"FAIL  internal/lang/go_clones.go: excess imported symbols  [file-import-weight]",
		"FAIL  cmd/ratchet/main.go:4: duplicate block matches :1  [ast-clone]",
		"FAIL  5 errors in 5 files",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("pretty scan missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "too ") || strings.Contains(out, " | ") || strings.Contains(out, "WARN") {
		t.Errorf("pretty scan must be binary FAIL without 'too X' or snippets:\n%s", out)
	}
	if strings.Index(out, "cmd/ratchet/main.go") > strings.Index(out, "internal/analyze/analyze.go") {
		t.Errorf("findings must sort alphabetically by file:\n%s", out)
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
		"FAIL  6 errors",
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
		Repo:  "ratchet",
		Check: "window",
		Points: []ReplayPoint{
			{Index: 1, Date: "2027-01-01", SHA: "abc1234", ProdLOC: 1000, Dirs: 5, Errors: 3, Status: "PASS"},
			{Index: 11, Date: "2027-01-02", SHA: "def5678", ProdLOC: 1300, NetLOC: 300, Dirs: 6, Errors: 5, Status: "ALERT", AlertRules: map[string]int{"window-file-creep": 1}},
		},
		AlertCheckpoints: 1,
		WindowRuleCounts: map[string]int{"window-file-creep": 1},
	}
	if err := Replay(&repBuf, "pretty", res); err != nil {
		t.Fatalf("Replay pretty: %v", err)
	}
	if !strings.Contains(repBuf.String(), "1→11 (10c)") || !strings.Contains(repBuf.String(), "ALERT") {
		t.Errorf("unexpected replay window pretty:\n%s", repBuf.String())
	}

	var heatBuf bytes.Buffer
	heat := ReplayResult{
		Repo: "ratchet",
		Points: []ReplayPoint{
			{Index: 1, Date: "2027-01-01", ProdLOC: 500, Errors: 4, FileLOC: map[string]int{"a.go": 250, "b.go": 250}},
			{Index: 2, Date: "2027-01-02", ProdLOC: 500, Errors: 4, FileLOC: map[string]int{"a.go": 250, "b.go": 250}, FileDelta: map[string][2]int{"a.go": {100, 100}}},
			{Index: 3, Date: "2027-01-03", ProdLOC: 750, NetLOC: 250, Errors: 2, FileLOC: map[string]int{"b.go": 250, "c.go": 500}, FileDelta: map[string][2]int{"a.go": {0, 250}, "c.go": {500, 0}}},
		},
	}
	if err := Replay(&heatBuf, "pretty", heat); err != nil {
		t.Fatalf("Replay heatmap pretty: %v", err)
	}
	hOut := heatBuf.String()
	wantRow0 := strings.Repeat("· ", 18) + strings.Repeat(" ", 35)
	for _, want := range []string{"CHANNELS 0..z (tree order)", wowHeader, "Files", "2 → 2 files", wantRow0, "= =", "Z", "z", "scale A..Z + / a..z - / = rewrite", "unchanged = ·", "zoom: ratchet waterfall", "errors 4 → 2"} {
		if !strings.Contains(hOut, want) {
			t.Errorf("replay channel printout missing %q:\n%s", want, hOut)
		}
	}
	if strings.Count(hOut, wowHeader) != 2 {
		t.Errorf("expected channel header at top and bottom (2), got %d:\n%s", strings.Count(hOut, wowHeader), hOut)
	}

	heat.ChannelRange = [2]int{1, 15}
	var zoomBuf bytes.Buffer
	if err := Replay(&zoomBuf, "pretty", heat); err != nil {
		t.Fatalf("Replay zoomed pretty: %v", err)
	}
	zOut := zoomBuf.String()
	for _, want := range []string{"CHANNELS 0..e → 36 SUB-CHANNELS (0..z)", "Files in channel range", "a.go", "deleted", "b.go"} {
		if !strings.Contains(zOut, want) {
			t.Errorf("replay zoom printout missing %q:\n%s", want, zOut)
		}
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

func TestChannelGrid_StableTreeOrder(t *testing.T) {
	res := ReplayResult{
		Points: []ReplayPoint{
			{Index: 1, ProdLOC: 500, FileLOC: map[string]int{"cmd/app/main.go": 250, "internal/z/z.go": 250}},
			{Index: 2, ProdLOC: 750, FileLOC: map[string]int{"internal/m/m.go": 500, "internal/z/z.go": 250}, FileDelta: map[string][2]int{"cmd/app/main.go": {0, 250}, "internal/m/m.go": {500, 0}}},
			{Index: 3, ProdLOC: 750, FileLOC: map[string]int{"internal/m/m.go": 500, "internal/z/z.go": 250}},
		},
	}
	grid := buildChannelGrid(res)
	// Tree order: cmd/app/main.go (0..8), internal/m/m.go (9..26), internal/z/z.go (27..35).
	for c := 0; c < 9; c++ {
		if !grid.occupied[0][c] || grid.rows[1][c][1] == 0 || grid.occupied[2][c] {
			t.Errorf("ch %d (cmd): occ0=%v row1=%v occ2=%v", c, grid.occupied[0][c], grid.rows[1][c], grid.occupied[2][c])
		}
	}
	for c := 9; c < 27; c++ {
		if grid.occupied[0][c] || grid.rows[1][c][0] == 0 || !grid.occupied[2][c] {
			t.Errorf("ch %d (internal/m): occ0=%v row1=%v occ2=%v", c, grid.occupied[0][c], grid.rows[1][c], grid.occupied[2][c])
		}
	}
	for c := 27; c < 36; c++ {
		if !grid.occupied[0][c] || !grid.occupied[1][c] || !grid.occupied[2][c] || grid.rows[1][c] != [2]int{} {
			t.Errorf("ch %d (internal/z): must stay stable occupied", c)
		}
	}
}

func TestColorReplayNet_ZeroRewriteCyan(t *testing.T) {
	p := palette{color: true}
	untouched := colorReplayNet(p, 1, ReplayPoint{NetLOC: 0}, 3)
	rewrite := colorReplayNet(p, 1, ReplayPoint{NetLOC: 0, Added: 3, Deleted: 3}, 3)
	if untouched != p.dim("  0") {
		t.Errorf("untouched zero net = %q, want dim", untouched)
	}
	if rewrite != p.cyan("  0") {
		t.Errorf("rewrite zero net = %q, want cyan", rewrite)
	}
}

func TestWaterfall_P95OverflowAndWideCols(t *testing.T) {
	rows := make([][wowChannelCount][2]int, 2)
	for c := 0; c < 20; c++ {
		rows[0][c] = [2]int{100, 0}
		rows[1][c] = [2]int{100, 0}
	}
	rows[1][20] = [2]int{5000, 0}
	rows[1][21] = [2]int{0, 6000}
	capVal := computeScaleCap(rows, 6000)
	if capVal != 100 {
		t.Fatalf("computeScaleCap = %d, want 100", capVal)
	}
	p := palette{color: true}
	if got := renderHeatCell(p, [2]int{25, 0}, capVal); got != p.wrap(heatGrowCode(1), "L") {
		t.Errorf("sqrt mid cell (25/100) = %q, want L", got)
	}
	if got := renderHeatCell(p, [2]int{5000, 0}, capVal); got != p.wrap("1;38;5;196", "+") {
		t.Errorf("grow overflow = %q, want bold red +", got)
	}
	if got := renderHeatCell(p, [2]int{0, 6000}, capVal); got != p.wrap("1;38;5;46", "-") {
		t.Errorf("shrink overflow = %q, want bold green -", got)
	}

	cols := computeWowColWidths([]ReplayPoint{
		{ProdLOC: 241586, Errors: 4943, FileLOC: map[string]int{"a.go": 241586}},
		{ProdLOC: 251586, NetLOC: 10000, Errors: 4943, FileLOC: map[string]int{"a.go": 251586}},
	}, 11)
	if cols.locW != 7 || cols.errW != 5 || cols.netW != 7 {
		t.Errorf("unexpected wide col widths: %+v", cols)
	}
	if got := colorErrorCount(palette{color: false}, 4943, cols.errW); got != "4,943" {
		t.Errorf("colorErrorCount(4943) = %q, want 4,943", got)
	}
	if got := replayBadge(ReplayResult{Points: []ReplayPoint{{Errors: 4943}}}); got != "FAIL · 4,943 errors" {
		t.Errorf("replayBadge(4943) = %q, want FAIL · 4,943 errors", got)
	}
}
