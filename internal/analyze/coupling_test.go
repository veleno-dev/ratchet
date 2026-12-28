package analyze

import (
	"fmt"
	"strings"
	"testing"

	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
)

func repeatedBlock(prefix string, lines int) string {
	var sb strings.Builder
	for i := 1; i <= lines; i++ {
		fmt.Fprintf(&sb, "func %s%02d(v int) int { return v + %d }\n", prefix, i, i)
	}
	return sb.String()
}

func TestNearDuplicate_DetectIgnoreAndDiff(t *testing.T) {
	sharedBody := repeatedBlock("shared", 30)
	srcA := "package dup\n\n" + sharedBody
	srcB := "package dup\n\n// different header comment\n" + sharedBody + "func extra() int { return 0 }\n"
	srcDistinct := "package dup\n\n" + repeatedBlock("unique", 30)
	srcTest := "package dup\n\n" + sharedBody

	cfg := config.Default()
	cfg.Quality.NearDupMinLines = 25
	cfg.Quality.NearDupPct = 85

	baseFiles := []model.SourceFile{
		baseGoMod(),
		goFile("internal/dup/a.go", srcA),
		goFile("internal/dup/b.go", srcB),
		goFile("internal/dup/c.go", srcDistinct),
		goFile("internal/dup/a_test.go", srcTest),
	}
	baseRep := Analyze(baseFiles, cfg)
	scanViols := filterRule(ScanViolations(baseRep, cfg), "near-duplicate")
	if len(scanViols) != 1 || scanViols[0].File != "internal/dup/b.go" {
		t.Fatalf("got %+v, want 1 near-duplicate on internal/dup/b.go", scanViols)
	}
	if diffSame := filterRule(Diff(baseRep, baseRep, cfg), "near-duplicate"); len(diffSame) != 0 {
		t.Fatalf("expected grandfathered near-duplicate, got %+v", diffSame)
	}

	headFiles := append(append([]model.SourceFile(nil), baseFiles...), goFile("internal/dup/d.go", srcA))
	headRep := Analyze(headFiles, cfg)
	diffNew := filterRule(Diff(baseRep, headRep, cfg), "near-duplicate")
	if len(diffNew) != 2 {
		t.Fatalf("got %+v, want 2 new pairs involving internal/dup/d.go", diffNew)
	}

	cfg.Waivers = []config.Waiver{{Rule: "near-duplicate", Target: "internal/dup/d.go", Reason: "fixture"}}
	if waived := filterRule(Diff(baseRep, headRep, cfg), "near-duplicate"); len(waived) != 0 {
		t.Fatalf("expected waiver to suppress near-duplicate, got %+v", waived)
	}
}

func TestNearDuplicate_LongLineAndThreeCopies(t *testing.T) {
	sharedBody := repeatedBlock("shared", 30)
	longLine := "var blob = \"" + strings.Repeat("x", 1200) + "\"\n"
	cfg := config.Default()
	cfg.Quality.NearDupMinLines = 25
	cfg.Quality.NearDupPct = 85

	repLong := Analyze([]model.SourceFile{
		baseGoMod(),
		goFile("internal/long/a.go", "package long\n\n"+sharedBody+longLine),
		goFile("internal/long/b.go", "package long\n\n"+sharedBody),
	}, cfg)
	if got := filterRule(ScanViolations(repLong, cfg), "near-duplicate"); len(got) != 1 {
		t.Fatalf("expected 1 near-duplicate despite long line, got %+v", got)
	}

	files := []model.SourceFile{
		baseGoMod(),
		goFile("internal/ten/copy1.go", "package ten\n\n"+sharedBody),
		goFile("internal/ten/copy2.go", "package ten\n\n"+sharedBody),
		goFile("internal/ten/copy3.go", "package ten\n\n"+sharedBody),
	}
	for i := 4; i <= 10; i++ {
		files = append(files, goFile(fmt.Sprintf("internal/ten/other%d.go", i), "package ten\n\n"+repeatedBlock(fmt.Sprintf("u%d", i), 30)))
	}
	repTen := Analyze(files, cfg)
	if got := filterRule(ScanViolations(repTen, cfg), "near-duplicate"); len(got) < 2 {
		t.Fatalf("expected 3 copies in 10-file repo to trigger near-duplicate, got %+v", got)
	}
}

func TestNearDuplicate_BlamesNewFile(t *testing.T) {
	sharedBody := repeatedBlock("shared", 30)
	cfg := config.Default()
	cfg.Quality.NearDupMinLines = 25
	cfg.Quality.NearDupPct = 85

	baseRep := Analyze([]model.SourceFile{
		baseGoMod(),
		goFile("internal/pkg/z_existing.go", "package pkg\n\n"+sharedBody),
	}, cfg)
	headRep := Analyze([]model.SourceFile{
		baseGoMod(),
		goFile("internal/pkg/z_existing.go", "package pkg\n\n"+sharedBody),
		goFile("internal/pkg/a_new.go", "package pkg\n\n"+sharedBody),
	}, cfg)
	diffViols := filterRule(Diff(baseRep, headRep, cfg), "near-duplicate")
	if len(diffViols) != 1 || diffViols[0].Target != "internal/pkg/a_new.go" || diffViols[0].File != "internal/pkg/a_new.go" {
		t.Fatalf("expected blame on internal/pkg/a_new.go, got %+v", diffViols)
	}
}

func TestNearDuplicate_CrossLanguage(t *testing.T) {
	var pyLines strings.Builder
	for i := 1; i <= 30; i++ {
		fmt.Fprintf(&pyLines, "def item_%02d(val):\n    return val + %d\n", i, i)
	}
	cfg := config.Default()
	cfg.Quality.NearDupMinLines = 25
	cfg.Quality.NearDupPct = 85

	rep := Analyze([]model.SourceFile{
		goFile("services/one.py", pyLines.String()),
		goFile("services/two.py", "# copy\n"+pyLines.String()),
	}, cfg)
	viols := filterRule(ScanViolations(rep, cfg), "near-duplicate")
	if len(viols) != 1 || viols[0].Target != "services/two.py" {
		t.Fatalf("got %+v, want 1 python near-duplicate on services/two.py", viols)
	}
}

func TestASTClone_ScanDiffAndThreeCopies(t *testing.T) {
	cloneBody := `
	total := 0
	count := 0
	for i := 0; i < len(items); i++ {
		val := items[i]
		if val > limit {
			total += val * 2
			count++
		} else if val > 0 {
			total += val
			count++
		}
	}
	if count == 0 {
		return 0
	}
	avg := total / count
	if total > 100 {
		return total - avg
	}
	return total + avg
`
	baseSrc := "package clone\n\nfunc alpha(items []int, limit int) int {" + cloneBody + "}\n"
	betaSrc := "package clone\n\nfunc beta(values []int, bound int) int {" +
		strings.ReplaceAll(strings.ReplaceAll(cloneBody, "items", "values"), "limit", "bound") + "}\n"
	gammaSrc := "package clone\n\nfunc gamma(nums []int, cap int) int {" +
		strings.ReplaceAll(strings.ReplaceAll(cloneBody, "items", "nums"), "limit", "cap") + "}\n"

	cfg := config.Default()
	cfg.Quality.CloneMinTokens = 30

	baseRep := Analyze([]model.SourceFile{baseGoMod(), goFile("internal/clone/z_existing.go", baseSrc)}, cfg)
	if got := filterRule(ScanViolations(baseRep, cfg), "ast-clone"); len(got) != 0 {
		t.Fatalf("single func should not trigger ast-clone, got %+v", got)
	}

	headRep := Analyze([]model.SourceFile{
		baseGoMod(),
		goFile("internal/clone/a_new.go", betaSrc),
		goFile("internal/clone/z_existing.go", baseSrc),
	}, cfg)
	scanViols := filterRule(ScanViolations(headRep, cfg), "ast-clone")
	if len(scanViols) != 1 {
		t.Fatalf("expected exactly 1 ast-clone (no double emit), got %+v", scanViols)
	}
	diffViols := filterRule(Diff(baseRep, headRep, cfg), "ast-clone")
	if len(diffViols) != 1 || diffViols[0].Target != "internal/clone/a_new.go" {
		t.Fatalf("expected diff ast-clone blaming internal/clone/a_new.go, got %+v", diffViols)
	}
	if got := filterRule(Diff(headRep, headRep, cfg), "ast-clone"); len(got) != 0 {
		t.Fatalf("expected grandfathered ast-clone, got %+v", got)
	}
	win := EvaluateWindow(baseRep, headRep, WindowStats{Commits: 2}, cfg)
	if len(filterRule(win.Violations, "ast-clone")) != 1 {
		t.Fatalf("expected EvaluateWindow to include ast-clone, got %+v", win.Violations)
	}

	threeRep := Analyze([]model.SourceFile{
		baseGoMod(),
		goFile("internal/clone/a.go", baseSrc),
		goFile("internal/clone/b.go", betaSrc),
		goFile("internal/clone/c.go", gammaSrc),
	}, cfg)
	if got := filterRule(ScanViolations(threeRep, cfg), "ast-clone"); len(got) != 2 {
		t.Fatalf("expected 2 maximal ast-clone findings for 3 identical files, got %+v", got)
	}

	cfg.Waivers = []config.Waiver{{Rule: "ast-clone", Target: "internal/clone/a_new.go", Reason: "accepted"}}
	if waived := filterRule(Diff(baseRep, headRep, cfg), "ast-clone"); len(waived) != 0 {
		t.Fatalf("expected waiver to suppress ast-clone, got %+v", waived)
	}
}

func TestPkgHub_ScanDiffAndWaiver(t *testing.T) {
	makeRepo := func(extraCaller bool) []model.SourceFile {
		files := []model.SourceFile{
			baseGoMod(),
			goFile("internal/hub/hub.go", `package hub
import (
	"example.com/app/internal/out1"
	"example.com/app/internal/out2"
)
func Run() int { return out1.One() + out2.Two() }
`),
			goFile("internal/out1/out1.go", "package out1\nfunc One() int { return 1 }\n"),
			goFile("internal/out2/out2.go", "package out2\nfunc Two() int { return 2 }\n"),
			goFile("internal/in1/in1.go", "package in1\nimport \"example.com/app/internal/hub\"\nfunc Call() int { return hub.Run() }\n"),
			goFile("internal/in2/in2.go", "package in2\nimport \"example.com/app/internal/hub\"\nfunc Call() int { return hub.Run() }\n"),
		}
		if extraCaller {
			files = append(files, goFile("internal/in3/in3.go", "package in3\nimport \"example.com/app/internal/hub\"\nfunc Call() int { return hub.Run() }\n"))
		}
		return files
	}

	cfg := config.Default()
	cfg.Quality.HubMinFanIn = 2
	cfg.Quality.HubMinFanOut = 2

	baseRep := Analyze(makeRepo(false), cfg)
	headRep := Analyze(makeRepo(true), cfg)

	scanViols := filterRule(ScanViolations(baseRep, cfg), "pkg-hub")
	if len(scanViols) != 1 || scanViols[0].Target != "internal/hub" {
		t.Fatalf("got %+v, want 1 pkg-hub on internal/hub", scanViols)
	}
	if same := filterRule(Diff(baseRep, baseRep, cfg), "pkg-hub"); len(same) != 0 {
		t.Fatalf("expected grandfathered pkg-hub, got %+v", same)
	}
	grown := filterRule(Diff(baseRep, headRep, cfg), "pkg-hub")
	if len(grown) != 1 || grown[0].Base != 4 || grown[0].Head != 5 {
		t.Fatalf("got %+v, want pkg-hub growth 4 -> 5", grown)
	}
	cfg.Waivers = []config.Waiver{{Rule: "pkg-hub", Target: "internal/hub", Reason: "core"}}
	if waived := filterRule(Diff(baseRep, headRep, cfg), "pkg-hub"); len(waived) != 0 {
		t.Fatalf("expected waiver to suppress pkg-hub, got %+v", waived)
	}
}

func TestPkgIsland_LocalCollisionAndRootPkg(t *testing.T) {
	cfg := config.Default()
	cfg.Quality.IslandMinFiles = 4

	localCollision := Analyze([]model.SourceFile{
		baseGoMod(),
		goFile("internal/bag/a.go", "package bag\nfunc a() int { return 1 }\n"),
		goFile("internal/bag/b.go", "package bag\nfunc b() int { a := 2; return a }\n"),
		goFile("internal/bag/c.go", "package bag\nfunc c() int { return 3 }\n"),
		goFile("internal/bag/d.go", "package bag\nfunc d() int { return 4 }\n"),
	}, cfg)
	viols := filterRule(ScanViolations(localCollision, cfg), "pkg-island")
	if len(viols) != 1 || viols[0].Head != 4 {
		t.Fatalf("local var collision falsely merged files: got %+v, want 4 islands", viols)
	}

	rootRep := Analyze([]model.SourceFile{
		baseGoMod(),
		goFile("a.go", "package rootpkg\nfunc A() int { return 1 }\n"),
		goFile("b.go", "package rootpkg\nfunc B() int { return 2 }\n"),
		goFile("c.go", "package rootpkg\nfunc C() int { return 3 }\n"),
		goFile("d.go", "package rootpkg\nfunc D() int { return 4 }\n"),
	}, cfg)
	rootViols := filterRule(ScanViolations(rootRep, cfg), "pkg-island")
	if len(rootViols) != 1 || rootViols[0].Target != "." || !strings.HasPrefix(rootViols[0].Message, ". has ") {
		t.Fatalf("expected root pkg target '.' and clean message, got %+v", rootViols)
	}
}

func TestFileImportWeight_V2AndShadowing(t *testing.T) {
	src := `package weight

import (
	"example.com/foo/bar/v2"
	"net/url"
)

type local struct{ a, b, c, d int }

func run(u local) int {
	x := bar.One() + bar.Two() + bar.Three() + bar.Four()
	url := u
	return x + url.a + url.b + url.c + url.d
}
`
	cfg := config.Default()
	cfg.Quality.MaxFileImportSyms = 3

	rep := Analyze([]model.SourceFile{baseGoMod(), goFile("internal/weight/w.go", src)}, cfg)
	got := rep.FileImportWeights["internal/weight/w.go"]
	if got != 4 {
		t.Fatalf("got weight=%d, want 4 (bar/v2 symbols counted, shadowed url ignored)", got)
	}
}
