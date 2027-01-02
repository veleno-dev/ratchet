package analyze

import (
	"fmt"
	"strings"
	"testing"

	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
)

func goFile(path, src string) model.SourceFile {
	return model.SourceFile{Path: path, Data: []byte(src)}
}

func baseGoMod() model.SourceFile {
	return model.SourceFile{Path: "go.mod", Data: []byte("module example.com/app\n\ngo 1.24\n")}
}

func filterRule(viols []model.Violation, rule string) []model.Violation {
	var out []model.Violation
	for _, v := range viols {
		if v.Rule == rule {
			out = append(out, v)
		}
	}
	return out
}

func TestForbiddenSuffix_TypesAndFields(t *testing.T) {
	files := []model.SourceFile{
		baseGoMod(),
		goFile("internal/store/store.go", `package store

type ReaderIface interface{ Read() }
type ServiceInterface interface{ Run() }
type Interface interface{ Any() }
type RepoImpl struct{}
type ParseHelper struct{}
type StringUtil struct{}

type Card struct {
	ReposJSON string
	rawJSON   string
	JSON      string
	Name      string
}

func (Card) MarshalJSON() ([]byte, error) { return nil, nil }
`),
	}
	rep := Analyze(files, config.Default())
	viols := filterRule(ScanViolations(rep, config.Default()), "forbidden-suffix")
	if len(viols) != 6 {
		t.Fatalf("got %d violations, want 6: %+v", len(viols), viols)
	}
	for _, v := range viols {
		if strings.Contains(v.Target, "MarshalJSON") ||
			strings.HasSuffix(v.Target, ".Interface") ||
			strings.HasSuffix(v.Target, "Card.rawJSON") ||
			strings.HasSuffix(v.Target, "Card.JSON") ||
			strings.HasSuffix(v.Target, "Card.Name") {
			t.Errorf("unexpected violation target: %s", v.Target)
		}
	}
}

func TestTestName_TokenizeAndThresholds(t *testing.T) {
	words, maxRun := tokenizeTestName("TestHTTPServer_ParsesJSONBody")
	if len(words) != 5 || maxRun != 3 {
		t.Fatalf("tokenizeTestName got words=%v maxRun=%d, want 5 words maxRun 3", words, maxRun)
	}

	files := []model.SourceFile{
		baseGoMod(),
		goFile("internal/auth/auth_test.go", `package auth

import "testing"

func TestAuth_ValidToken(t *testing.T) {}
func TestForumBackfillPoisonServerErrorItemIsCountedOncePerPassAndDropped(t *testing.T) {}
func TestAuth_WhenExpiredTokenArrivesWithRefreshFlagEnabled(t *testing.T) {}
`),
	}
	cfg := config.Default()
	rep := Analyze(files, cfg)
	viols := filterRule(ScanViolations(rep, cfg), "test-name")
	if len(viols) != 2 {
		t.Fatalf("got %d violations, want 2: %+v", len(viols), viols)
	}
}

func TestTelescopingWrapper_FuncsAndMethods(t *testing.T) {
	files := []model.SourceFile{
		baseGoMod(),
		goFile("internal/rpc/handler.go", `package rpc

func handle(req string) string { return req }
func handleWithGate(req string) string { return handle(req) }
func handleWithGateAndLog(req string) string { return handleWithGate(req) }
func standaloneWithOptions(req string) string { return req }

type Server struct{}

func (s *Server) serve(req string) string { return req }
func (s *Server) serveWithTLS(req string) string { return s.serve(req) }
func (s *Server) serveWithLogs(req string) string { return req }
`),
	}
	rep := Analyze(files, config.Default())
	viols := filterRule(ScanViolations(rep, config.Default()), "telescoping-wrapper")
	if len(viols) != 3 {
		t.Fatalf("got %d violations, want 3: %+v", len(viols), viols)
	}
	got := map[string]bool{}
	for _, v := range viols {
		got[v.Target] = true
	}
	for _, want := range []string{
		"example.com/app/internal/rpc.handleWithGate",
		"example.com/app/internal/rpc.handleWithGateAndLog",
		"example.com/app/internal/rpc.Server.serveWithTLS",
	} {
		if !got[want] {
			t.Errorf("missing violation %s in %v", want, got)
		}
	}
}

func TestCodeGolf_MapBoolVowellessMultiAssign(t *testing.T) {
	files := []model.SourceFile{
		baseGoMod(),
		goFile("internal/golf/golf.go", `package golf

func chk(ok bool) string {
	return map[bool]string{true: "yes", false: "no"}[ok]
}

func db() {}
func http() {}
func grpc() {}
func tcp() {}
func _rng() {}

type box struct{ val int }

func makeVal() int { return 1 }

func assignDemo(limit int, items []int) (int, int, int) {
	var first, second, third int
	first, second = items[0], items[1]
	first, second = second, first
	first, second = second, first+second
	first, second, third = 1, 2, 3
	var left, right box
	left.val, right.val = makeVal(), makeVal()
	for i, j := 0, limit-1; i < j; i, j = i+1, j-1 {
		first += i
	}
	return first, second, third
}
`),
	}
	rep := Analyze(files, config.Default())
	viols := filterRule(ScanViolations(rep, config.Default()), "code-golf")
	if len(viols) != 5 {
		t.Fatalf("got %d violations, want 5: %+v", len(viols), viols)
	}
	for _, v := range viols {
		if strings.HasSuffix(v.Target, ".db") || strings.HasSuffix(v.Target, ".http") ||
			strings.HasSuffix(v.Target, ".grpc") || strings.HasSuffix(v.Target, ".tcp") {
			t.Errorf("exempt protocol name flagged: %s", v.Target)
		}
	}
}

func TestFuncComplexity_AndParams(t *testing.T) {
	files := []model.SourceFile{
		baseGoMod(),
		goFile("internal/logic/logic.go", `package logic

type Worker struct{}

func (w *Worker) Process(alpha, beta int, gamma, delta, epsilon, zeta string) int {
	total := 0
	if alpha > 0 && beta > 0 || gamma != "" { // if(+1) &&(+1) ||(+1) = 3
		for i := 0; i < alpha; i++ { // for(+1+1) = 2
			if i%2 == 0 { // if(+1+2) = 3
				total++
			} else if i%3 == 0 { // else-if(+1) = 1
				total += 2
			} else { // else(+1) = 1
				total--
			}
		}
	}
	switch delta { // switch(+1) = 1, cases = 0
	case "a":
		total++
	case "b":
		total += 2
	}
	if total > 10 { // if(+1) = 1
		return w.Process(alpha-1, beta, gamma, delta, epsilon, zeta) // recursion(+1) = 1
	}
	return total
}
`),
	}
	cfg := config.Default()
	cfg.Quality.MaxCognitive = 10
	cfg.Quality.MaxParams = 5
	rep := Analyze(files, cfg)

	comp := filterRule(ScanViolations(rep, cfg), "func-complexity")
	if len(comp) != 1 || comp[0].Head != 13 {
		t.Fatalf("func-complexity got %+v, want 1 with head=13", comp)
	}
	params := filterRule(ScanViolations(rep, cfg), "func-params")
	if len(params) != 1 || params[0].Head != 6 {
		t.Fatalf("func-params got %+v, want 1 with head=6 (receiver excluded)", params)
	}
}

func TestFileHygiene_JunkAndMixedStyle(t *testing.T) {
	files := []model.SourceFile{
		baseGoMod(),
		goFile("internal/pkg/decide_only.go", "package pkg\n"),
		goFile("internal/pkg/runjson.go", "package pkg\n"),
		goFile("internal/pkg/middleware.go", "package pkg\n"),
		goFile("internal/pkg/configuration.go", "package pkg\n"),
		goFile("internal/pkg/valid.go", "package pkg\n"),
		goFile("internal/pkg/output.go", "package pkg\n"),
		goFile("internal/pkg/utils.go", "package pkg\n"),
		goFile("internal/pkg/types.go", "package pkg\n"),
		goFile("internal/osonly/foo_linux.go", "package osonly\n"),
		goFile("internal/osonly/runjson.go", "package osonly\n"),
	}
	rep := Analyze(files, config.Default())
	viols := filterRule(ScanViolations(rep, config.Default()), "file-hygiene")
	if len(viols) != 3 {
		t.Fatalf("got %d violations, want 3 (utils.go, types.go, pkg/runjson.go): %+v", len(viols), viols)
	}
	for _, v := range viols {
		if strings.Contains(v.File, "middleware.go") ||
			strings.Contains(v.File, "configuration.go") ||
			strings.Contains(v.File, "valid.go") ||
			strings.Contains(v.File, "output.go") ||
			strings.Contains(v.File, "osonly/") {
			t.Errorf("false-positive file-hygiene violation: %s", v.File)
		}
	}
}

func TestCodeGolf_LineShiftGrandfathered(t *testing.T) {
	baseSrc := `package shift

func flag(ok bool) string {
	return map[bool]string{true: "a", false: "b"}[ok]
}
`
	shiftedSrc := `package shift

// added comment line
// another comment line
func flag(ok bool) string {
	return map[bool]string{true: "a", false: "b"}[ok]
}
`
	addedSrc := `package shift

func flag(ok bool) string {
	first := map[bool]string{true: "a", false: "b"}[ok]
	second := map[bool]string{true: "c", false: "d"}[ok]
	return first + second
}
`
	cfg := config.Default()
	baseRep := Analyze([]model.SourceFile{baseGoMod(), goFile("internal/shift/shift.go", baseSrc)}, cfg)
	shiftedRep := Analyze([]model.SourceFile{baseGoMod(), goFile("internal/shift/shift.go", shiftedSrc)}, cfg)
	addedRep := Analyze([]model.SourceFile{baseGoMod(), goFile("internal/shift/shift.go", addedSrc)}, cfg)

	if got := filterRule(Diff(baseRep, shiftedRep, cfg), "code-golf"); len(got) != 0 {
		t.Fatalf("line shift should be grandfathered, got %+v", got)
	}
	if got := filterRule(Diff(baseRep, addedRep, cfg), "code-golf"); len(got) != 1 {
		t.Fatalf("second map-bool in same func should fail, got %+v", got)
	}
}

func TestComplexity_ReceiverParenAndLabels(t *testing.T) {
	src := `package edge

type Inner struct{}
func (Inner) Validate() error { return nil }

type Outer struct{ Inner Inner }
func (o *Outer) Validate() error {
	return o.Inner.Validate()
}

func boolParens(a, b, c bool) int {
	if a && (b && c) {
		return 1
	}
	if (a || b) || c {
		return 2
	}
	return 0
}

func labeledLoop(items []int) {
outer:
	for _, item := range items {
		if item < 0 {
			break outer
		}
		if item == 0 {
			continue outer
		}
	}
}
`
	rep := Analyze([]model.SourceFile{baseGoMod(), goFile("internal/edge/edge.go", src)}, config.Default())
	byName := map[string]int{}
	for _, fm := range rep.FuncMetrics {
		if !fm.IsTest {
			byName[fm.Key] = fm.Cognitive
		}
	}
	if got := byName["example.com/app/internal/edge.Outer.Validate"]; got != 0 {
		t.Errorf("Outer.Validate cognitive = %d, want 0 (child call is not recursion)", got)
	}
	if got := byName["example.com/app/internal/edge.boolParens"]; got != 4 {
		t.Errorf("boolParens cognitive = %d, want 4 (two ifs + two single bool runs)", got)
	}
	if got := byName["example.com/app/internal/edge.labeledLoop"]; got != 7 {
		t.Errorf("labeledLoop cognitive = %d, want 7 (for + 2 nested ifs + 2 labeled jumps)", got)
	}
}

func TestQualityDiff_GrandfatheringWaiversModes(t *testing.T) {
	baseSrc := `package svc

type LegacyIface interface{ Do() }

func complexFunc(a, b, c, d, e, f int) int {
	if a > 0 {
		if b > 0 {
			return a + b
		}
	}
	return 0
}
`
	headSrc := `package svc

type LegacyIface interface{ Do() }
type AddedImpl struct{}

func complexFunc(a, b, c, d, e, f, g int) int {
	if a > 0 {
		if b > 0 {
			if c > 0 {
				return a + b + c
			}
		}
	}
	return 0
}
`
	cfg := config.Default()
	cfg.Quality.MaxCognitive = 2
	cfg.Quality.MaxParams = 5
	cfg.Quality.Mode = "error"
	cfg.Quality.SetRuleMode("forbidden-suffix", "error")
	cfg.Quality.SetRuleMode("code-golf", "off")

	baseRep := Analyze([]model.SourceFile{baseGoMod(), goFile("internal/svc/svc.go", baseSrc)}, cfg)
	headRep := Analyze([]model.SourceFile{baseGoMod(), goFile("internal/svc/svc.go", headSrc)}, cfg)

	viols := Diff(baseRep, headRep, cfg)
	suffix := filterRule(viols, "forbidden-suffix")
	if len(suffix) != 1 || suffix[0].Target != "example.com/app/internal/svc.AddedImpl" || suffix[0].Severity != model.SeverityError {
		t.Fatalf("forbidden-suffix got %+v, want AddedImpl as error", suffix)
	}
	comp := filterRule(viols, "func-complexity")
	if len(comp) != 1 || comp[0].Base != 3 || comp[0].Head != 6 || comp[0].Severity != model.SeverityError {
		t.Fatalf("func-complexity got %+v, want 3->6 error", comp)
	}
	params := filterRule(viols, "func-params")
	if len(params) != 1 || params[0].Base != 6 || params[0].Head != 7 {
		t.Fatalf("func-params got %+v, want 6->7", params)
	}

	// Waiver suppresses AddedImpl.
	cfg.Waivers = []config.Waiver{{Rule: "forbidden-suffix", Target: "example.com/app/internal/svc.AddedImpl", Reason: "legacy"}}
	waived := filterRule(Diff(baseRep, headRep, cfg), "forbidden-suffix")
	if len(waived) != 0 {
		t.Fatalf("expected waiver to suppress violation, got %+v", waived)
	}
}

func TestFuncTail_PercentilesAndDiffRegression(t *testing.T) {
	makeFuncs := func(longLOC int, addNewLong bool) []model.SourceFile {
		var sb strings.Builder
		sb.WriteString("package tail\n\n")
		for i := 1; i <= 19; i++ {
			fmt.Fprintf(&sb, "func fn%02d() int {\n\treturn %d\n}\n\n", i, i)
		}
		sb.WriteString("func fn20() int {\n")
		for i := 0; i < longLOC-2; i++ {
			sb.WriteString("\t_ = 1\n")
		}
		sb.WriteString("\treturn 20\n}\n")
		if addNewLong {
			sb.WriteString("\nfunc addedLong() int {\n")
			for i := 0; i < 95; i++ {
				sb.WriteString("\t_ = 1\n")
			}
			sb.WriteString("\treturn 0\n}\n")
		}
		return []model.SourceFile{baseGoMod(), goFile("internal/tail/tail.go", sb.String())}
	}

	cfg := config.Default()
	cfg.Quality.TailMinFuncs = 20
	cfg.Quality.NewFuncLOC = 90

	baseRep := Analyze(makeFuncs(10, false), cfg)
	headRep := Analyze(makeFuncs(40, true), cfg)
	if baseRep.FuncTail.Count != 20 || baseRep.FuncTail.P50 != 3 {
		t.Fatalf("unexpected base FuncTail: %+v", baseRep.FuncTail)
	}
	if headRep.FuncTail.P99 <= baseRep.FuncTail.P99 {
		t.Fatalf("expected head p99 > base p99: base=%+v head=%+v", baseRep.FuncTail, headRep.FuncTail)
	}

	viols := filterRule(Diff(baseRep, headRep, cfg), "func-tail")
	targets := map[string]bool{}
	for _, v := range viols {
		targets[v.Target] = true
	}
	if !targets["example.com/app/internal/tail.addedLong"] || !targets["repo:p99"] {
		t.Fatalf("expected addedLong and repo:p99 violations, got %+v", viols)
	}

	win := EvaluateWindow(baseRep, headRep, WindowStats{Commits: 3}, cfg)
	if len(filterRule(win.Violations, "func-tail")) == 0 {
		t.Fatalf("expected EvaluateWindow to include func-tail violations")
	}
}

func TestGoSilentCatch_AndSuppress(t *testing.T) {
	src := `package quiet

func doWork() error { return nil }
type closer struct{}
func (closer) Close() error { return nil }

func noisy(err error) {
	//nolint:errcheck
	if err != nil {
	}
	recover()
	defer recover()
	_ = doWork()
	var c closer
	_ = c.Close()
}
`
	testSrc := `package quiet
//nolint:all
`
	cfg := config.Default()
	rep := Analyze([]model.SourceFile{
		baseGoMod(),
		goFile("internal/quiet/quiet.go", src),
		goFile("internal/quiet/quiet_test.go", testSrc),
	}, cfg)
	viols := ScanViolations(rep, cfg)
	silent := filterRule(viols, "silent-catch")
	if len(silent) != 4 {
		t.Fatalf("got %d silent-catch violations, want 4: %+v", len(silent), silent)
	}
	for _, v := range silent {
		if strings.Contains(v.Message, "Close") {
			t.Errorf("excluded Close() flagged: %s", v.Message)
		}
	}
	suppress := filterRule(viols, "suppress-growth")
	if len(suppress) != 1 || suppress[0].File != "internal/quiet/quiet.go" {
		t.Fatalf("got %+v, want 1 suppress-growth in quiet.go", suppress)
	}
}

func TestFileHygiene_AllLanguages(t *testing.T) {
	files := []model.SourceFile{
		goFile("src/utils.ts", "export const x = 1\n"),
		goFile("src/helpers.tsx", "export const Y = () => null\n"),
		goFile("app/common.py", "x = 1\n"),
		goFile("app/server.py", "y = 1\n"),
	}
	rep := Analyze(files, config.Default())
	viols := filterRule(ScanViolations(rep, config.Default()), "file-hygiene")
	if len(viols) != 3 {
		t.Fatalf("got %d file-hygiene violations, want 3: %+v", len(viols), viols)
	}
}

func TestFuncTail_ExistingGrowth(t *testing.T) {
	build := func(bodyLines int) model.Report {
		var sb strings.Builder
		sb.WriteString("package grow\n\nfunc big() int {\n")
		for i := 0; i < bodyLines; i++ {
			sb.WriteString("\t_ = 1\n")
		}
		sb.WriteString("\treturn 0\n}\n")
		cfg := config.Default()
		cfg.Quality.NewFuncLOC = 20
		cfg.Quality.FuncLOCSlack = 5
		return Analyze([]model.SourceFile{baseGoMod(), goFile("internal/grow/grow.go", sb.String())}, cfg)
	}
	cfg := config.Default()
	cfg.Quality.NewFuncLOC = 20
	cfg.Quality.FuncLOCSlack = 5
	baseRep := build(25)
	smallGrow := build(30)
	bigGrow := build(32)
	if got := filterRule(Diff(baseRep, smallGrow, cfg), "func-tail"); len(got) != 0 {
		t.Fatalf("growth within slack flagged: %+v", got)
	}
	if got := filterRule(Diff(baseRep, bigGrow, cfg), "func-tail"); len(got) != 1 || got[0].Base != 28 || got[0].Head != 35 {
		t.Fatalf("expected existing func-tail 28->35, got %+v", got)
	}
}

func TestFileLOCFor_PerExtCap(t *testing.T) {
	cfg := config.Default()
	cfg.Caps.FileLOC = 100
	cfg.Caps.FileLOCByExt = map[string]int{".ts": 5}
	sixLines := "a\nb\nc\nd\ne\nf\n"
	files := []model.SourceFile{
		baseGoMod(),
		goFile("web/app.ts", sixLines),
		goFile("internal/ok/ok.go", "package ok\n\n\n\n\n\n"),
	}
	headRep := Analyze(files, cfg)
	scan := filterRule(ScanViolations(headRep, cfg), "file-loc")
	if len(scan) != 1 || scan[0].File != "web/app.ts" || !strings.Contains(scan[0].Message, "cap 5") {
		t.Fatalf("unexpected scan file-loc violations: %+v", scan)
	}
	diff := filterRule(Diff(model.Report{}, headRep, cfg), "file-loc")
	if len(diff) != 1 || diff[0].File != "web/app.ts" || !strings.Contains(diff[0].Message, "cap 5") {
		t.Fatalf("unexpected diff file-loc violations: %+v", diff)
	}
}
