package analyze

import (
	"fmt"
	"strings"
	"testing"

	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/lang"
	"github.com/veleno-dev/ratchet/internal/model"
	"github.com/veleno-dev/ratchet/internal/rules"
)

type contractCase struct {
	bad []model.SourceFile
	ok  []model.SourceFile
}

func srcFile(filePath, body string) model.SourceFile {
	return model.SourceFile{Path: filePath, Data: []byte(body)}
}

func repeatLines(line string, count int) string {
	var sb strings.Builder
	for i := 0; i < count; i++ {
		sb.WriteString(line)
	}
	return sb.String()
}

func goContractCases() map[string]contractCase {
	longBody := repeatLines("\ttotal += 1\n", 95)
	cloneBody := "\ta := x + 1\n\tb := a*2 + x\n\tc := b - 3 + a\n\td := c*4 - b\n\te := d + 5*c\n\tf := e - 6 + d\n\tg := f*7 - e\n\th := g + 8*f\n"
	return map[string]contractCase{
		"file-hygiene": {
			bad: []model.SourceFile{baseGoMod(), srcFile("internal/app/utils.go", "package app\n")},
			ok:  []model.SourceFile{baseGoMod(), srcFile("internal/app/billing.go", "package app\n")},
		},
		"code-golf": {
			bad: []model.SourceFile{baseGoMod(), srcFile("internal/app/golf.go", "package app\nfunc chk(ok bool) bool { return ok }\n")},
			ok:  []model.SourceFile{baseGoMod(), srcFile("internal/app/golf.go", "package app\nfunc checkReady(ok bool) bool { return ok }\n")},
		},
		"func-complexity": {
			bad: []model.SourceFile{baseGoMod(), srcFile("internal/app/cx.go", `package app
func branchy(a, b, c, d, e int) int {
	if a > 0 {
		if b > 0 {
			if c > 0 {
				if d > 0 {
					if e > 0 { return 1 }
				}
			}
		}
	}
	if a < 0 && b < 0 || c < 0 && d < 0 { return 2 }
	return 0
}
`)},
			ok: []model.SourceFile{baseGoMod(), srcFile("internal/app/cx.go", "package app\nfunc simple(a int) int {\n\tif a > 0 {\n\t\treturn a\n\t}\n\treturn 0\n}\n")},
		},
		"func-params": {
			bad: []model.SourceFile{baseGoMod(), srcFile("internal/app/params.go", "package app\nfunc wide(a, b, c, d, e, f int) int { return a }\n")},
			ok:  []model.SourceFile{baseGoMod(), srcFile("internal/app/params.go", "package app\nfunc narrow(a, b, c int) int { return a + b + c }\n")},
		},
		"func-tail": {
			bad: []model.SourceFile{baseGoMod(), srcFile("internal/app/long.go", "package app\nfunc longWork() int {\n\ttotal := 0\n"+longBody+"\treturn total\n}\n")},
			ok:  []model.SourceFile{baseGoMod(), srcFile("internal/app/long.go", "package app\nfunc shortWork() int {\n\treturn 1\n}\n")},
		},
		"ast-clone": {
			bad: []model.SourceFile{
				baseGoMod(),
				srcFile("internal/app/one.go", "package app\nfunc first(x int) int {\n"+cloneBody+"\treturn h\n}\n"),
				srcFile("internal/app/two.go", "package app\nfunc second(y int) int {\n"+cloneBody+"\treturn h\n}\n"),
			},
			ok: []model.SourceFile{
				baseGoMod(),
				srcFile("internal/app/one.go", "package app\nfunc first(x int) int { return x + 1 }\n"),
				srcFile("internal/app/two.go", "package app\nfunc second(y int) int { return y * 2 }\n"),
			},
		},
		"silent-catch": {
			bad: []model.SourceFile{baseGoMod(), srcFile("internal/app/catch.go", "package app\nfunc run(err error) {\n\tif err != nil {\n\t}\n}\n")},
			ok:  []model.SourceFile{baseGoMod(), srcFile("internal/app/catch.go", "package app\nfunc run(err error) error {\n\tif err != nil {\n\t\treturn err\n\t}\n\treturn nil\n}\n")},
		},
		"suppress-growth": {
			bad: []model.SourceFile{baseGoMod(), srcFile("internal/app/sup.go", "package app\n//nolint:errcheck\nfunc run() {}\n")},
			ok:  []model.SourceFile{baseGoMod(), srcFile("internal/app/sup.go", "package app\nfunc run() {}\n")},
		},
	}
}

func tsContractCases() map[string]contractCase {
	longBody := repeatLines("  total += 1;\n", 95)
	cloneBody := "  const a = x + 1;\n  const b = a * 2;\n  const c = b - 3;\n  const d = c + 4;\n  const e = d * 5;\n  const f = e - 6;\n"
	return map[string]contractCase{
		"file-hygiene": {
			bad: []model.SourceFile{srcFile("web/src/helpers.ts", "export const value = 1;\n")},
			ok:  []model.SourceFile{srcFile("web/src/billing.ts", "export const value = 1;\n")},
		},
		"code-golf": {
			bad: []model.SourceFile{srcFile("web/src/golf.ts", "export function chk(ok: boolean) { return ok; }\n")},
			ok:  []model.SourceFile{srcFile("web/src/golf.ts", "export function checkReady(ok: boolean) { return ok; }\n")},
		},
		"func-complexity": {
			bad: []model.SourceFile{srcFile("web/src/cx.ts", `export function branchy(a: number, b: number, c: number, d: number, e: number) {
  if (a > 0) {
    if (b > 0) {
      if (c > 0) {
        if (d > 0) {
          if (e > 0) { return 1; }
        }
      }
    }
  }
  if ((a < 0 && b < 0) || (c < 0 && d < 0)) { return 2; }
  return 0;
}
`)},
			ok: []model.SourceFile{srcFile("web/src/cx.ts", "export function simple(a: number) {\n  if (a > 0) { return a; }\n  return 0;\n}\n")},
		},
		"func-params": {
			bad: []model.SourceFile{srcFile("web/src/params.ts", "export function wide(a: number, b: number, c: number, d: number, e: number, f: number) { return a; }\n")},
			ok:  []model.SourceFile{srcFile("web/src/params.ts", "export function narrow(a: number, b: number) { return a + b; }\n")},
		},
		"func-tail": {
			bad: []model.SourceFile{srcFile("web/src/long.ts", "export function longWork() {\n  let total = 0;\n"+longBody+"  return total;\n}\n")},
			ok:  []model.SourceFile{srcFile("web/src/long.ts", "export function shortWork() {\n  return 1;\n}\n")},
		},
		"ast-clone": {
			bad: []model.SourceFile{
				srcFile("web/src/one.ts", "export function first(x: number) {\n"+cloneBody+"  return f;\n}\n"),
				srcFile("web/src/two.ts", "export function second(y: number) {\n"+cloneBody+"  return f;\n}\n"),
			},
			ok: []model.SourceFile{
				srcFile("web/src/one.ts", "export function first(x: number) { return x + 1; }\n"),
				srcFile("web/src/two.ts", "export function second(y: number) { return y * 2; }\n"),
			},
		},
		"silent-catch": {
			bad: []model.SourceFile{srcFile("web/src/catch.ts", "export function run() {\n  try { work(); } catch (err) {}\n}\n")},
			ok:  []model.SourceFile{srcFile("web/src/catch.ts", "export function run() {\n  try { work(); } catch (err) { throw err; }\n}\n")},
		},
		"suppress-growth": {
			bad: []model.SourceFile{srcFile("web/src/sup.ts", "// @ts-ignore\nexport const value = 1;\n")},
			ok:  []model.SourceFile{srcFile("web/src/sup.ts", "export const value = 1;\n")},
		},
	}
}

func pyContractCases() map[string]contractCase {
	longBody := repeatLines("    total += 1\n", 95)
	cloneBody := "    a = x + 1\n    b = a * 2 + x\n    c = b - 3 + a\n    d = c * 4 - b\n    e = d + 5 * c\n    f = e - 6 + d\n    g = f * 7 - e\n    h = g + 8 * f\n"
	return map[string]contractCase{
		"file-hygiene": {
			bad: []model.SourceFile{srcFile("py/common.py", "def run():\n    return 1\n")},
			ok:  []model.SourceFile{srcFile("py/billing.py", "def run():\n    return 1\n")},
		},
		"code-golf": {
			bad: []model.SourceFile{srcFile("py/golf.py", "def chk(ok):\n    return ok\n")},
			ok:  []model.SourceFile{srcFile("py/golf.py", "def check_ready(ok):\n    return ok\n")},
		},
		"func-complexity": {
			bad: []model.SourceFile{srcFile("py/cx.py", `def branchy(a, b, c, d, e):
    if a > 0:
        if b > 0:
            if c > 0:
                if d > 0:
                    if e > 0:
                        return 1
    if (a < 0 and b < 0) or (c < 0 and d < 0):
        return 2
    return 0
`)},
			ok: []model.SourceFile{srcFile("py/cx.py", "def simple(a):\n    if a > 0:\n        return a\n    return 0\n")},
		},
		"func-params": {
			bad: []model.SourceFile{srcFile("py/params.py", "def wide(a, b, c, d, e, f):\n    return a\n")},
			ok:  []model.SourceFile{srcFile("py/params.py", "def narrow(a, b):\n    return a + b\n")},
		},
		"func-tail": {
			bad: []model.SourceFile{srcFile("py/long.py", "def long_work():\n    total = 0\n"+longBody+"    return total\n")},
			ok:  []model.SourceFile{srcFile("py/long.py", "def short_work():\n    return 1\n")},
		},
		"ast-clone": {
			bad: []model.SourceFile{
				srcFile("py/one.py", "def first(x):\n"+cloneBody+"    return h\n"),
				srcFile("py/two.py", "def second(y):\n"+cloneBody+"    return h\n"),
			},
			ok: []model.SourceFile{
				srcFile("py/one.py", "def first(x):\n    return x + 1\n"),
				srcFile("py/two.py", "def second(y):\n    return y * 2\n"),
			},
		},
		"silent-catch": {
			bad: []model.SourceFile{srcFile("py/catch.py", "def run():\n    try:\n        work()\n    except ValueError:\n        pass\n")},
			ok:  []model.SourceFile{srcFile("py/catch.py", "def run():\n    try:\n        work()\n    except ValueError:\n        raise\n")},
		},
		"suppress-growth": {
			bad: []model.SourceFile{srcFile("py/sup.py", "value = 1  # noqa: F401\n")},
			ok:  []model.SourceFile{srcFile("py/sup.py", "value = 1\n")},
		},
	}
}

func TestUniversalContract_AllLanguages(t *testing.T) {
	fixtures := map[model.Lang]map[string]contractCase{
		model.LangGo: goContractCases(),
		model.LangTS: tsContractCases(),
		model.LangPy: pyContractCases(),
	}
	cfg := config.Default()
	emptyBase := Analyze(nil, cfg)

	for _, rule := range rules.Load().UniversalContractRules() {
		for _, analyzer := range lang.ContractAnalyzers() {
			name := fmt.Sprintf("%s/%s", rule.ID, analyzer.Lang())
			t.Run(name, func(t *testing.T) {
				byRule, hasLang := fixtures[analyzer.Lang()]
				if !hasLang {
					t.Fatalf("missing contract fixture set for language %s", analyzer.Lang())
				}
				tc, hasRule := byRule[rule.ID]
				if !hasRule {
					t.Fatalf("missing contract fixture for rule %s in language %s", rule.ID, analyzer.Lang())
				}
				badViols := filterRule(Diff(emptyBase, Analyze(tc.bad, cfg), cfg), rule.ID)
				if len(badViols) == 0 {
					t.Errorf("bad fixture did not trigger rule %s for %s", rule.ID, analyzer.Lang())
				}
				okViols := filterRule(Diff(emptyBase, Analyze(tc.ok, cfg), cfg), rule.ID)
				if len(okViols) != 0 {
					t.Errorf("ok fixture unexpectedly triggered rule %s for %s: %+v", rule.ID, analyzer.Lang(), okViols)
				}
			})
		}
	}
}

func TestTSAndPyRules_DiffAndScan(t *testing.T) {
	cfg := config.Default()
	emptyBase := Analyze(nil, cfg)

	tsxSrc := `export function parseBlocks(text: string): string[] {
  const out: string[] = [];
  for (const line of text.split("\n")) {
    const trimmed = line.trim();
    if (!trimmed) continue;
    if (trimmed.startsWith("#")) {
      out.push("h:" + trimmed);
    } else if (trimmed.startsWith("-")) {
      out.push("li:" + trimmed);
    } else if (trimmed.startsWith(">")) {
      out.push("q:" + trimmed);
    } else {
      out.push("p:" + trimmed);
    }
  }
  const normalized = out.map((item) => item.toLowerCase());
  const filtered = normalized.filter((item) => item.length > 2);
  const joined = filtered.join("|");
  const split = joined.split("|");
  const mapped = split.map((item) => item.trim());
  const finalOut: string[] = [];
  for (const item of mapped) {
    finalOut.push(item);
  }
  return finalOut;
}

export function FirstCard(props: { data: any }) {
  const [a, setA] = createSignal(1);
  const [b, setB] = createSignal(2);
  const [c, setC] = createSignal(3);
  const [d, setD] = createSignal(4);
  const [e, setE] = createSignal(5);
  const [f, setF] = createSignal(6);
  const [g, setG] = createSignal(7);
  return <div>{props.data}</div>;
}

export function SecondCard() {
  return <span>ok</span>;
}
`
	pySrc := `def outer(items, *args, **kwargs):
    import json
    def inner(item):
        step1 = item.strip()
        step2 = step1.lower()
        step3 = step2.replace("-", "_")
        step4 = step3 + "_ok"
        step5 = len(step4)
        step6 = step5 + 1
        return json.dumps([step4, step6])
    try:
        items._secret = 1
        return [inner(item) for item in items]
    except Exception:
        return []
`
	rep := Analyze([]model.SourceFile{
		srcFile("web/src/Card.tsx", tsxSrc),
		srcFile("py/runner.py", pySrc),
	}, cfg)
	diffViols := Diff(emptyBase, rep, cfg)
	scanViols := ScanViolations(rep, cfg)

	wantRules := []string{
		"tsx-components-per-file",
		"tsx-mixed-logic",
		"tsx-hook-sprawl",
		"ts-any-leak",
		"py-nested-def",
		"py-inline-import",
		"py-monkey-patch",
		"py-kwargs-soup",
		"py-broad-except",
	}
	for _, want := range wantRules {
		if len(filterRule(diffViols, want)) == 0 {
			t.Errorf("Diff missing expected rule %s", want)
		}
		if len(filterRule(scanViols, want)) == 0 {
			t.Errorf("ScanViolations missing expected rule %s", want)
		}
	}
}

func TestTSAndPyRules_RemainingRules(t *testing.T) {
	cfg := config.Default()
	emptyBase := Analyze(nil, cfg)

	bigComp := "export function BigCard() {\n" + repeatLines("  const line = 1;\n", 102) + "  return <div>ok</div>;\n}\n"
	deepCB := "export function deep() {\n  fetchA(() => {\n    fetchB(() => {\n      fetchC(() => {\n        return 1;\n      });\n    });\n  });\n}\n"
	var exports strings.Builder
	for i := 0; i <= cfg.Quality.MaxTSExports; i++ {
		fmt.Fprintf(&exports, "export const v%d = %d;\n", i, i)
	}
	var pyTop strings.Builder
	for i := 0; i <= cfg.Quality.MaxPyTopLevel; i++ {
		fmt.Fprintf(&pyTop, "item_%d = %d\n", i, i)
	}

	rep := Analyze([]model.SourceFile{
		srcFile("web/src/BigCard.tsx", bigComp),
		srcFile("web/src/callbacks.ts", deepCB),
		srcFile("web/src/barrel.ts", exports.String()),
		srcFile("py/script.py", pyTop.String()),
	}, cfg)
	diffViols := Diff(emptyBase, rep, cfg)
	scanViols := ScanViolations(rep, cfg)

	for _, want := range []string{"tsx-component-loc", "ts-callback-depth", "ts-export-sprawl", "py-top-level-sprawl"} {
		if len(filterRule(diffViols, want)) == 0 {
			t.Errorf("Diff missing expected rule %s", want)
		}
		if len(filterRule(scanViols, want)) == 0 {
			t.Errorf("ScanViolations missing expected rule %s", want)
		}
	}
}

func TestPyRules_LineShiftGrandfathered(t *testing.T) {
	cfg := config.Default()
	cloneBody := "    a = x + 1\n    b = a * 2 + x\n    c = b - 3 + a\n    d = c * 4 - b\n    e = d + 5 * c\n    f = e - 6 + d\n"
	baseSrc := `def outer(x, *args, **kwargs):
    import json
    a = 1; b = 2
    c = a if x > 0 else b if x < 0 else 0
    x._secret = 1
    helper(**extra_kwargs)
    try:
        return json.dumps([a, b, c])
    except Exception:
        pass
def first(x):
` + cloneBody + `    return f
def second(x):
` + cloneBody + `    return f
`
	shiftedSrc := "# added header\n\n\n" + baseSrc
	baseRep := Analyze([]model.SourceFile{srcFile("py/shift.py", baseSrc)}, cfg)
	headRep := Analyze([]model.SourceFile{srcFile("py/shift.py", shiftedSrc)}, cfg)

	if viols := Diff(baseRep, headRep, cfg); len(viols) != 0 {
		t.Fatalf("expected line shift to grandfather existing findings, got %+v", viols)
	}
}
