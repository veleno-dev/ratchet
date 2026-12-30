package lang

import (
	"fmt"
	"strings"
	"testing"

	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
)

func testTSConfig() config.Config {
	return config.Default()
}

func hasFinding(findings []model.QualityFinding, rule, substr string) bool {
	for _, f := range findings {
		if f.Rule != rule {
			continue
		}
		if substr == "" || strings.Contains(f.Message, substr) || strings.Contains(f.Key, substr) {
			return true
		}
	}
	return false
}

func findMetric(funcs []model.FuncMetric, name string) (model.FuncMetric, bool) {
	for _, fm := range funcs {
		if fm.Name == name {
			return fm, true
		}
	}
	return model.FuncMetric{}, false
}

func TestTSLex_MultiCharAndKinds(t *testing.T) {
	src := "const a = 42 / 2;\n" +
		"const s = `hi ${x && y || z ?? w}`;\n" +
		"const r = /a[b/c]+/gi;\n" +
		"const ok = a === 1 && b !== 2 && c <= 3 && d >= 4;\n" +
		"const fn = (n: number) => n;\n"
	toks := lexTS(src)

	wantSyms := map[string]bool{"&&": false, "||": false, "??": false, "===": false, "!==": false, "<=": false, ">=": false, "=>": false}
	var hasNum, hasStr bool
	for _, tok := range toks {
		if tok.kind == tsNum && tok.val == "42" {
			hasNum = true
		}
		if tok.kind == tsStr {
			hasStr = true
		}
		if tok.kind == tsSym {
			if _, ok := wantSyms[tok.val]; ok {
				wantSyms[tok.val] = true
			}
		}
	}
	if !hasNum || !hasStr {
		t.Fatalf("expected both tsNum and tsStr tokens, got num=%v str=%v", hasNum, hasStr)
	}
	for sym, seen := range wantSyms {
		if !seen {
			t.Errorf("missing multi-char operator %q", sym)
		}
	}
}

func TestTSExtract_ResultAndFuncs(t *testing.T) {
	src := `import { helper } from "./helper";

export function processItems(items: string[], limit: number, flag: boolean) {
	if (items.length === 0) {
		return [];
	}
	for (const item of items) {
		if (flag && item.length > limit) {
			return [item];
		}
	}
	return items;
}

export const DoubleValue = (x: number, y: number) => {
	return x + y;
};

export class Runner {
	async execute(input: string, mode: string) {
		if (mode === "fast") {
			return input;
		}
		return input;
	}
}
`
	res := extractTSResult([]model.SourceFile{{Path: "src/app.ts", Data: []byte(src)}}, testTSConfig())
	if res.Lang != model.LangTS {
		t.Fatalf("expected LangTS, got %q", res.Lang)
	}
	if len(res.Files) != 1 || len(res.Files[0].Imports) != 1 || len(res.Files[0].Types) != 1 {
		t.Fatalf("expected 1 file, 1 import, 1 class type, got %+v", res.Files)
	}
	proc, ok := findMetric(res.Funcs, "processItems")
	if !ok {
		t.Fatalf("missing processItems metric in %+v", res.Funcs)
	}
	if proc.Params != 3 {
		t.Errorf("processItems params: got %d, want 3", proc.Params)
	}
	if proc.Cognitive < 5 {
		t.Errorf("processItems cognitive: got %d, want >= 5", proc.Cognitive)
	}
	if proc.LOC < 10 {
		t.Errorf("processItems LOC: got %d, want >= 10", proc.LOC)
	}
	dbl, ok := findMetric(res.Funcs, "DoubleValue")
	if !ok || dbl.Params != 2 {
		t.Errorf("expected DoubleValue with 2 params, got %+v ok=%v", dbl, ok)
	}
	exec, ok := findMetric(res.Funcs, "execute")
	if !ok || exec.Params != 2 || exec.Cognitive != 1 {
		t.Errorf("expected Runner.execute with 2 params and cog 1, got %+v ok=%v", exec, ok)
	}
}

func TestTSClones_CrossAndIntraFile(t *testing.T) {
	dupBody := `
	const stepOne = normalizeInput(alpha);
	const stepTwo = validateInput(stepOne);
	const stepThree = enrichPayload(stepTwo);
	const stepFour = formatOutput(stepThree);
	const stepFive = persistRecord(stepFour);
	return stepFive;`
	fileA := model.SourceFile{
		Path: "src/a.ts",
		Data: []byte("export function first(alpha: string) {" + dupBody + "\n}\nexport function second(beta: string) {" + dupBody + "\n}\n"),
	}
	fileB := model.SourceFile{
		Path: "src/b.ts",
		Data: []byte("export function third(gamma: string) {" + dupBody + "\n}\n"),
	}
	res := extractTSResult([]model.SourceFile{fileA, fileB}, testTSConfig())
	clones := DetectClones([]Result{res}, 15)
	if len(clones) < 2 {
		t.Fatalf("expected >= 2 clone findings (intra + cross), got %d: %+v", len(clones), clones)
	}
	var hasIntra, hasCross bool
	for _, c := range clones {
		if c.File == "src/a.ts" {
			hasIntra = true
		}
		if c.File == "src/b.ts" {
			hasCross = true
		}
	}
	if !hasIntra || !hasCross {
		t.Errorf("expected both intra-file and cross-file clones, got %+v", clones)
	}
}

func TestTSQuality_UniversalRules(t *testing.T) {
	cases := []struct {
		name  string
		path  string
		src   string
		rule  string
		match string
		want  bool
	}{
		{
			name:  "vowelless name",
			path:  "src/golf.ts",
			src:   "export function prs(input: string) { return input; }\n",
			rule:  "code-golf",
			match: "prs",
			want:  true,
		},
		{
			name:  "semicolon pack",
			path:  "src/golf.ts",
			src:   "const a = 1; const b = 2;\n",
			rule:  "code-golf",
			match: "semicolon",
			want:  true,
		},
		{
			name:  "for loop ok",
			path:  "src/ok.ts",
			src:   "for (let i = 0; i < 10; i++) { sum += i; }\n",
			rule:  "code-golf",
			match: "semicolon",
			want:  false,
		},
		{
			name:  "nested ternary",
			path:  "src/golf.ts",
			src:   "const label = a ? 1 : b ? 2 : 3;\n",
			rule:  "code-golf",
			match: "nested-ternary",
			want:  true,
		},
		{
			name:  "simple ternary ok",
			path:  "src/ok.ts",
			src:   "const label = a ? 1 : 2;\n",
			rule:  "code-golf",
			match: "nested-ternary",
			want:  false,
		},
		{
			name:  "empty catch",
			path:  "src/err.ts",
			src:   "try { run(); } catch (err) {}\n",
			rule:  "silent-catch",
			match: "",
			want:  true,
		},
		{
			name:  "suppress marker",
			path:  "src/sup.ts",
			src:   "// eslint-disable-next-line no-console\nconsole.log(1);\n",
			rule:  "suppress-growth",
			match: "eslint-disable",
			want:  true,
		},
	}

	cfg := testTSConfig()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := extractTSResult([]model.SourceFile{{Path: tc.path, Data: []byte(tc.src)}}, cfg)
			got := hasFinding(res.QualityFindings, tc.rule, tc.match)
			if got != tc.want {
				t.Errorf("rule=%s match=%q got=%v want=%v findings=%+v", tc.rule, tc.match, got, tc.want, res.QualityFindings)
			}
		})
	}
}

func TestTSQuality_TSRules(t *testing.T) {
	cfg := testTSConfig()
	cbSrc := `export function load() {
	fetchA(() => {
		fetchB(() => {
			fetchC(() => {
				return 1;
			});
		});
	});
}
`
	res := extractTSResult([]model.SourceFile{{Path: "src/cb.ts", Data: []byte(cbSrc)}}, cfg)
	if !hasFinding(res.QualityFindings, "ts-callback-depth", "") {
		t.Errorf("expected ts-callback-depth finding, got %+v", res.QualityFindings)
	}

	anySrc := "export function wrap(value: any) { return value as any; }\n"
	anyRes := extractTSResult([]model.SourceFile{{Path: "src/any.ts", Data: []byte(anySrc)}}, cfg)
	if !hasFinding(anyRes.QualityFindings, "ts-any-leak", ": any") || !hasFinding(anyRes.QualityFindings, "ts-any-leak", "as any") {
		t.Errorf("expected : any and as any findings, got %+v", anyRes.QualityFindings)
	}

	testRes := extractTSResult([]model.SourceFile{{Path: "src/any.test.ts", Data: []byte(anySrc)}}, cfg)
	if hasFinding(testRes.QualityFindings, "ts-any-leak", "") {
		t.Errorf("did not expect ts-any-leak in test file, got %+v", testRes.QualityFindings)
	}

	var exportBuf strings.Builder
	for i := 0; i <= cfg.Quality.MaxTSExports; i++ {
		fmt.Fprintf(&exportBuf, "export const item%d = %d;\n", i, i)
	}
	expRes := extractTSResult([]model.SourceFile{{Path: "src/exports.ts", Data: []byte(exportBuf.String())}}, cfg)
	if !hasFinding(expRes.QualityFindings, "ts-export-sprawl", "") {
		t.Errorf("expected ts-export-sprawl finding, got %+v", expRes.QualityFindings)
	}
}

func TestTSXQuality_Rules(t *testing.T) {
	cfg := testTSConfig()
	cfg.Quality.MaxComponentLOC = 10
	cfg.Quality.MaxMixedLogicLOC = 5
	cfg.Quality.MaxStateHooks = 2
	cfg.Quality.MaxEffectHooks = 1

	var buf strings.Builder
	buf.WriteString("export function Header() {\n  return <header>hi</header>;\n}\n\n")
	buf.WriteString("export const BigCard = () => {\n")
	buf.WriteString("  const [a] = useState(0);\n")
	buf.WriteString("  const [b] = createSignal(0);\n")
	buf.WriteString("  const [c] = useReducer(fn, 0);\n")
	buf.WriteString("  useEffect(() => {}, []);\n")
	buf.WriteString("  createEffect(() => {});\n")
	for i := 0; i < 8; i++ {
		fmt.Fprintf(&buf, "  const line%d = %d;\n", i, i)
	}
	buf.WriteString("  return <div>{a + b + c}</div>;\n}\n\n")
	buf.WriteString("function computeTotal(items: number[]) {\n")
	buf.WriteString("  let total = 0;\n")
	buf.WriteString("  for (const item of items) {\n")
	buf.WriteString("    total += item;\n")
	buf.WriteString("  }\n")
	buf.WriteString("  return total;\n}\n")

	res := extractTSResult([]model.SourceFile{{Path: "src/BigCard.tsx", Data: []byte(buf.String())}}, cfg)
	for _, want := range []struct {
		rule  string
		match string
	}{
		{"tsx-components-per-file", ""},
		{"tsx-component-loc", "BigCard"},
		{"tsx-mixed-logic", "computeTotal"},
		{"tsx-hook-sprawl", "state hooks"},
		{"tsx-hook-sprawl", "effect hooks"},
	} {
		if !hasFinding(res.QualityFindings, want.rule, want.match) {
			t.Errorf("missing finding rule=%s match=%q in %+v", want.rule, want.match, res.QualityFindings)
		}
	}
}

func TestTSLex_JSXSelfClosingBraceBalance(t *testing.T) {
	src := `export function Card() {
  return (
    <div>
      <Icon name="ok" />
      <span>done</span>
    </div>
  );
}
export function Other() {
  return <div>ok</div>;
}
`
	toks := lexTS(src)
	balance := 0
	for _, tok := range toks {
		if tok.kind == tsSym && tok.val == "{" {
			balance++
		} else if tok.kind == tsSym && tok.val == "}" {
			balance--
		}
	}
	if balance != 0 {
		t.Fatalf("expected balanced braces after JSX self-closing and closing tags, got balance=%d", balance)
	}
	res := extractTSResult([]model.SourceFile{{Path: "src/Card.tsx", Data: []byte(src)}}, testTSConfig())
	if !hasFinding(res.QualityFindings, "tsx-components-per-file", "") {
		t.Errorf("expected both Card and Other to be detected, got %+v", res.QualityFindings)
	}
}

func TestTSQuality_InlineObjectTypeSemicolons(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{name: "type alias", src: "export type Props = { title: string; count?: number };\n"},
		{name: "interface", src: "export interface Row { id: string; label?: string; }\n"},
		{name: "param type", src: "export function render(opts: { width: number; height: number }) { return opts; }\n"},
		{name: "inline annotation", src: "const box: { left: number; top?: number } = { left: 0 };\n"},
	}
	cfg := testTSConfig()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := extractTSResult([]model.SourceFile{{Path: "src/types.ts", Data: []byte(tc.src)}}, cfg)
			if hasFinding(res.QualityFindings, "code-golf", "semicolon") {
				t.Errorf("unexpected semicolon finding for %q: %+v", tc.src, res.QualityFindings)
			}
		})
	}
}

func TestTSXQuality_NestedHandlerNotMixedLogic(t *testing.T) {
	cfg := testTSConfig()
	cfg.Quality.MaxComponentLOC = 100
	cfg.Quality.MaxMixedLogicLOC = 5

	src := `export function Panel() {
  const handleSubmit = (event: Event) => {
    event.preventDefault();
    const first = 1;
    const second = 2;
    const third = first + second;
    return third;
  };
  return <button onClick={handleSubmit}>Go</button>;
}
`
	res := extractTSResult([]model.SourceFile{{Path: "src/Panel.tsx", Data: []byte(src)}}, cfg)
	if hasFinding(res.QualityFindings, "tsx-mixed-logic", "handleSubmit") {
		t.Errorf("nested handler must not trigger tsx-mixed-logic, got %+v", res.QualityFindings)
	}
}

func TestTSLex_JSXDivisionAfterBrace(t *testing.T) {
	src := "const view = <span>{a} / {b}</span>;\n"
	toks := lexTS(src)
	var hasSlash bool
	var hasB bool
	for _, tok := range toks {
		if tok.kind == tsSym && tok.val == "/" {
			hasSlash = true
		}
		if tok.kind == tsWord && tok.val == "b" {
			hasB = true
		}
	}
	if !hasSlash || !hasB {
		t.Fatalf("expected / and b tokens in JSX division, got %+v", toks)
	}
}

func TestTSQuality_TemplateAdjacentTernaries(t *testing.T) {
	src := "const msg = `${a ? \"x\" : \"y\"} ${b ? \"z\" : \"\"}`;\n"
	res := extractTSResult([]model.SourceFile{{Path: "src/tpl.ts", Data: []byte(src)}}, testTSConfig())
	if hasFinding(res.QualityFindings, "code-golf", "nested-ternary") {
		t.Errorf("adjacent template ternaries must not be nested, got %+v", res.QualityFindings)
	}
}

func TestTSFuncs_ASIArrowAndDestructuredParam(t *testing.T) {
	src := `export const first = ({ a, b }: Opts) => a + b
export const second = (x: number) => x * 2
`
	res := extractTSResult([]model.SourceFile{{Path: "src/arrows.ts", Data: []byte(src)}}, testTSConfig())
	first, ok := findMetric(res.Funcs, "first")
	if !ok {
		t.Fatalf("missing first func in %+v", res.Funcs)
	}
	if first.Params != 1 {
		t.Errorf("first params: got %d, want 1", first.Params)
	}
	if first.LOC != 1 {
		t.Errorf("first LOC: got %d, want 1", first.LOC)
	}
	second, ok := findMetric(res.Funcs, "second")
	if !ok || second.Params != 1 || second.LOC != 1 {
		t.Errorf("second: got %+v ok=%v, want params=1 loc=1", second, ok)
	}
}

func TestTSClones_ForLoopWithLessThan(t *testing.T) {
	dupBody := `
	for (let i = 0; i < n; i++) {
		const stepOne = normalizeItem(i);
		const stepTwo = validateItem(stepOne);
		const stepThree = storeItem(stepTwo);
	}`
	fileA := model.SourceFile{
		Path: "src/loop_a.ts",
		Data: []byte("export function runA(n: number) {" + dupBody + "\n}\nexport function runB(n: number) {" + dupBody + "\n}\n"),
	}
	res := extractTSResult([]model.SourceFile{fileA}, testTSConfig())
	clones := DetectClones([]Result{res}, 12)
	if len(clones) == 0 {
		t.Fatalf("expected clones with for-loop < condition, got none")
	}
}

func TestTSQuality_PropertyForSemicolon(t *testing.T) {
	src := "foo(obj.for);\nconst a = 1; const b = 2;\n"
	res := extractTSResult([]model.SourceFile{{Path: "src/prop.ts", Data: []byte(src)}}, testTSConfig())
	if !hasFinding(res.QualityFindings, "code-golf", "semicolon") {
		t.Errorf("expected semicolon finding after obj.for, got %+v", res.QualityFindings)
	}
}

func TestTSFuncs_CognitiveBoolAndNest(t *testing.T) {
	src := `export function check(a: boolean, b: boolean, c: boolean) {
	return a && b && c;
}
export function guard(a: boolean, b: boolean) {
	if (a)
		return 1;
	if (b) {
		return 2;
	}
	return 0;
}
`
	res := extractTSResult([]model.SourceFile{{Path: "src/cog.ts", Data: []byte(src)}}, testTSConfig())
	check, ok := findMetric(res.Funcs, "check")
	if !ok || check.Cognitive != 1 {
		t.Errorf("check cognitive: got %d ok=%v, want 1", check.Cognitive, ok)
	}
	guard, ok := findMetric(res.Funcs, "guard")
	if !ok || guard.Cognitive != 2 {
		t.Errorf("guard cognitive: got %d ok=%v, want 2", guard.Cognitive, ok)
	}
}

func TestTSQuality_LineShiftKeyStability(t *testing.T) {
	cfg := testTSConfig()
	base := "const a = 1; const b = 2;\n" +
		"const c = x ? 1 : y ? 2 : 3;\n" +
		"try { run(); } catch (err) {}\n" +
		"export function f(v: any) { return v; }\n"
	shifted := "\n\n\n" + base

	resBase := extractTSResult([]model.SourceFile{{Path: "src/shift.ts", Data: []byte(base)}}, cfg)
	resShift := extractTSResult([]model.SourceFile{{Path: "src/shift.ts", Data: []byte(shifted)}}, cfg)
	if len(resBase.QualityFindings) == 0 || len(resBase.QualityFindings) != len(resShift.QualityFindings) {
		t.Fatalf("expected equal finding counts, got %d vs %d", len(resBase.QualityFindings), len(resShift.QualityFindings))
	}
	for i := range resBase.QualityFindings {
		if resBase.QualityFindings[i].Key != resShift.QualityFindings[i].Key {
			t.Errorf("key shifted for %s: %q vs %q", resBase.QualityFindings[i].Rule, resBase.QualityFindings[i].Key, resShift.QualityFindings[i].Key)
		}
	}
}
