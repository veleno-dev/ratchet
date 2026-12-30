package lang

import (
	"fmt"
	"strings"
	"testing"

	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
)

func pyRulesCount(findings []model.QualityFinding, rule string) int {
	count := 0
	for _, f := range findings {
		if f.Rule == rule {
			count++
		}
	}
	return count
}

func TestPyFuncs_MetricsAndMethods(t *testing.T) {
	src := `import os

class Service:
    def run(self, user, role, active=True):
        if active and role == "admin":
            for item in user:
                if item or active:
                    return item
        elif role == "guest":
            return "a" if active else "b"
        else:
            return None

    @classmethod
    def make(cls, config):
        return cls()

async def fetch_all(
    client,
    url,
    timeout=10,
):
    async with client.get(url) as resp:
        return resp
`
	res := extractPyResult([]model.SourceFile{{Path: "pkg/service.py", Data: []byte(src)}}, config.Default())
	if len(res.Files) != 1 || len(res.Files[0].Types) != 1 {
		t.Fatalf("expected 1 file with 1 class, got %d files", len(res.Files))
	}
	byName := map[string]model.FuncMetric{}
	for _, fn := range res.Funcs {
		byName[fn.Name] = fn
	}
	run, ok := byName["Service.run"]
	if !ok {
		t.Fatalf("missing Service.run metric in %v", byName)
	}
	if run.Params != 3 {
		t.Errorf("Service.run params = %d, want 3 (excluding self)", run.Params)
	}
	if run.Cognitive < 8 {
		t.Errorf("Service.run cognitive = %d, want >= 8", run.Cognitive)
	}
	if makeFn, ok := byName["Service.make"]; !ok || makeFn.Params != 1 {
		t.Errorf("Service.make = %+v (ok=%v), want params=1", makeFn, ok)
	}
	if fetch, ok := byName["fetch_all"]; !ok || fetch.Params != 3 || fetch.LOC != 7 {
		t.Errorf("fetch_all = %+v (ok=%v), want params=3 loc=7", fetch, ok)
	}
}

func TestPyClones_CrossAndIntraFile(t *testing.T) {
	body := `    step_one = compute(alpha)
    step_two = transform(step_one)
    if step_two is None:
        return default_value
    result = finalize(step_two, beta)
    return result
`
	srcA := "def first(alpha, beta):\n" + body + "\ndef second(gamma, delta):\n" + body
	srcB := "def third(one, two):\n" + body
	res := extractPyResult([]model.SourceFile{
		{Path: "pkg/a.py", Data: []byte(srcA)},
		{Path: "pkg/b.py", Data: []byte(srcB)},
	}, config.Default())
	clones := DetectClones([]Result{res}, 20)
	if len(clones) < 2 {
		t.Fatalf("expected at least 2 clone findings (intra + cross), got %d: %+v", len(clones), clones)
	}
	var hasIntra, hasCross bool
	for _, f := range clones {
		if strings.Contains(f.Message, "pkg/a.py") && f.File == "pkg/a.py" {
			hasIntra = true
		}
		if f.File == "pkg/b.py" {
			hasCross = true
		}
	}
	if !hasIntra || !hasCross {
		t.Errorf("expected intra=%v cross=%v in %+v", hasIntra, hasCross, clones)
	}
}

func TestPyQuality_CodeGolfAndSuppress(t *testing.T) {
	src := `import os  # noqa: F401

def fnc(a, b, c):
    x = 1; y = 2
    z = a if x > 0 else b if y > 0 else c
    return z  # type: ignore[return-value]
`
	res := extractPyResult([]model.SourceFile{{Path: "pkg/golf.py", Data: []byte(src)}}, config.Default())
	if got := pyRulesCount(res.QualityFindings, "code-golf"); got != 3 {
		t.Errorf("code-golf = %d, want 3 (vowelless, semicolon, ternary); findings=%+v", got, res.QualityFindings)
	}
	if got := pyRulesCount(res.QualityFindings, "suppress-growth"); got != 2 {
		t.Errorf("suppress-growth = %d, want 2; findings=%+v", got, res.QualityFindings)
	}
}

func TestPyQuality_SilentAndBroadExcept(t *testing.T) {
	cases := []struct {
		name       string
		src        string
		wantSilent int
		wantBroad  int
	}{
		{
			name:       "bare_pass",
			src:        "def run():\n    try:\n        work()\n    except:\n        pass\n",
			wantSilent: 1,
			wantBroad:  1,
		},
		{
			name:       "exception_continue",
			src:        "def run():\n    for x in xs:\n        try:\n            work(x)\n        except Exception:\n            continue\n",
			wantSilent: 1,
			wantBroad:  1,
		},
		{
			name:       "exception_ellipsis",
			src:        "def run():\n    try:\n        work()\n    except ValueError:\n        ...\n",
			wantSilent: 1,
			wantBroad:  0,
		},
		{
			name:       "exception_reraise",
			src:        "def run():\n    try:\n        work()\n    except Exception as err:\n        log(err)\n        raise\n",
			wantSilent: 0,
			wantBroad:  0,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := extractPyResult([]model.SourceFile{{Path: "pkg/err.py", Data: []byte(tc.src)}}, config.Default())
			if got := pyRulesCount(res.QualityFindings, "silent-catch"); got != tc.wantSilent {
				t.Errorf("silent-catch = %d, want %d", got, tc.wantSilent)
			}
			if got := pyRulesCount(res.QualityFindings, "py-broad-except"); got != tc.wantBroad {
				t.Errorf("py-broad-except = %d, want %d", got, tc.wantBroad)
			}
		})
	}
}

func TestPyQuality_PythonRules(t *testing.T) {
	src := `def outer(x):
    import json
    def long_inner(a):
        b = a + 1
        c = b + 2
        d = c + 3
        e = d + 4
        f = e + 5
        g = f + 6
        return g
    def second_inner():
        return 1
    return long_inner(x) + second_inner()

def patch(obj, fn):
    obj._secret = 42
    obj.bound = MethodType(fn, obj)

def passthrough(*args, **kwargs):
    return helper(**extra_kwargs)

def my_decorator(fn):
    def wrapper(*args, **kwargs):
        return fn(*args, **kwargs)
    return wrapper
`
	res := extractPyResult([]model.SourceFile{{Path: "pkg/rules.py", Data: []byte(src)}}, config.Default())
	if got := pyRulesCount(res.QualityFindings, "py-nested-def"); got != 2 {
		t.Errorf("py-nested-def = %d, want 2 (long inner + multi); findings=%+v", got, res.QualityFindings)
	}
	if got := pyRulesCount(res.QualityFindings, "py-inline-import"); got != 1 {
		t.Errorf("py-inline-import = %d, want 1", got)
	}
	if got := pyRulesCount(res.QualityFindings, "py-monkey-patch"); got != 2 {
		t.Errorf("py-monkey-patch = %d, want 2", got)
	}
	if got := pyRulesCount(res.QualityFindings, "py-kwargs-soup"); got != 2 {
		t.Errorf("py-kwargs-soup = %d, want 2 (passthrough + **extra_kwargs, decorator exempt); findings=%+v", got, res.QualityFindings)
	}
}

func TestPyQuality_TopLevelSprawl(t *testing.T) {
	var b strings.Builder
	b.WriteString("import os\n\n")
	for i := 0; i < 27; i++ {
		fmt.Fprintf(&b, "val_%d = %d\n", i, i)
	}
	b.WriteString("def main():\n    return 0\n\nif __name__ == '__main__':\n    main()\n")

	res := extractPyResult([]model.SourceFile{{Path: "scripts/run.py", Data: []byte(b.String())}}, config.Default())
	if got := pyRulesCount(res.QualityFindings, "py-top-level-sprawl"); got != 1 {
		t.Errorf("py-top-level-sprawl = %d, want 1; findings=%+v", got, res.QualityFindings)
	}
}

func TestPyQuality_SkipsTestFiles(t *testing.T) {
	src := `def bad(*args, **kwargs):
    import os
    try:
        pass
    except:
        pass
`
	res := extractPyResult([]model.SourceFile{{Path: "tests/test_app.py", Data: []byte(src)}}, config.Default())
	if len(res.QualityFindings) != 0 || len(res.Funcs) != 0 || len(res.cloneBlocks) != 0 {
		t.Errorf("expected test file to be skipped for quality/funcs/clones, got %+v", res)
	}
}

func TestPyCognitive_RulesAndBoolRuns(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want int
	}{
		{
			name: "elif_else_flat",
			src:  "def f(a, b, c):\n    if a:\n        return 1\n    elif b:\n        if c:\n            return 2\n    else:\n        return 3\n",
			want: 5, // if(1) + elif(1) + nested if(2) + else(1)
		},
		{
			name: "try_excluded_except_branch",
			src:  "def f():\n    try:\n        if a:\n            work()\n    except ValueError:\n        if b:\n            recover()\n",
			want: 4, // try(0) + if(1) + except(1) + nested if(2)
		},
		{
			name: "bool_operator_runs",
			src:  "def f(a, b, c, d, e):\n    if a and b and c or d or e:\n        return 1\n",
			want: 3, // if(1) + 'and' run(1) + 'or' run(1)
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := extractPyResult([]model.SourceFile{{Path: "pkg/cx.py", Data: []byte(tc.src)}}, config.Default())
			if len(res.Funcs) != 1 || res.Funcs[0].Cognitive != tc.want {
				t.Fatalf("got funcs=%+v, want cognitive=%d", res.Funcs, tc.want)
			}
		})
	}
}

func TestPyQuality_WrapsAndEdgeCases(t *testing.T) {
	src := `def trace(fn):
    @functools.wraps(fn)
    def inner(*args, **kwargs):
        return fn(*args, **kwargs)
    return inner

def typed(*args: int, **kwargs: str):
    return len(args) + len(kwargs)

def pairs(x, a, b, c, d):
    return a if x else b, c if x else d

def broad_space():
    try:
        work()
    except :
        log()
`
	res := extractPyResult([]model.SourceFile{{Path: "pkg/edge.py", Data: []byte(src)}}, config.Default())
	if got := pyRulesCount(res.QualityFindings, "py-kwargs-soup"); got != 0 {
		t.Errorf("py-kwargs-soup = %d, want 0; findings=%+v", got, res.QualityFindings)
	}
	if got := pyRulesCount(res.QualityFindings, "code-golf"); got != 0 {
		t.Errorf("code-golf = %d, want 0; findings=%+v", got, res.QualityFindings)
	}
	if got := pyRulesCount(res.QualityFindings, "py-broad-except"); got != 1 {
		t.Errorf("py-broad-except = %d, want 1; findings=%+v", got, res.QualityFindings)
	}
}
