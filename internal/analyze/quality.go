package analyze

import (
	"fmt"
	"math"
	"path"
	"sort"
	"strings"
	"unicode"

	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/lang"
	"github.com/veleno-dev/ratchet/internal/model"
)

var junkDrawerFiles = map[string]bool{
	"util.go":    true,
	"utils.go":   true,
	"helper.go":  true,
	"helpers.go": true,
	"common.go":  true,
	"misc.go":    true,
	"ops.go":     true,
	"types.go":   true,
}

var buildTagSuffixes = []string{
	"_linux", "_darwin", "_windows", "_amd64", "_arm64",
	"_unix", "_bsd", "_wasm", "_cgo", "_nocgo",
}

var singleEnglishWords = map[string]bool{
	"valid": true, "output": true, "outline": true, "checkout": true, "logout": true, "subset": true, "preset": true, "preload": true,
	"prefetch": true, "newline": true, "checklist": true, "resend": true, "timeout": true, "payload": true, "callback": true, "fallback": true,
	"snapshot": true, "endpoint": true, "workflow": true, "pipeline": true, "manifest": true, "baseline": true, "overview": true, "feedback": true,
	"rollback": true, "shutdown": true, "startup": true, "cleanup": true, "setup": true, "backup": true, "lookup": true, "layout": true,
	"config": true, "server": true, "client": true, "router": true, "parser": true, "render": true, "source": true, "window": true,
	"replay": true, "budget": true, "report": true, "schema": true, "cursor": true, "buffer": true, "stream": true, "worker": true,
	"runner": true, "loader": true, "writer": true, "reader": true, "filter": true, "logger": true, "tracer": true, "health": true,
	"access": true, "signin": true, "signup": true, "verify": true, "import": true, "export": true, "update": true, "delete": true,
	"create": true, "insert": true, "select": true, "search": true, "detail": true, "header": true, "footer": true, "module": true,
	"plugin": true, "engine": true, "policy": true, "signal": true, "digest": true, "ledger": true, "record": true, "result": true,
	"thread": true, "socket": true, "handle": true, "object": true, "target": true, "prefix": true, "suffix": true, "string": true,
	"struct": true, "method": true, "switch": true, "branch": true, "commit": true, "remote": true, "origin": true, "master": true,
	"mirror": true, "deploy": true, "docker": true, "github": true,
}

var compoundFileTokens = map[string]bool{
	"run": true, "json": true, "yaml": true, "toml": true, "html": true, "http": true, "grpc": true, "sql": true, "auth": true, "user": true,
	"file": true, "line": true, "func": true, "type": true, "test": true, "diff": true, "scan": true, "check": true, "parse": true, "build": true,
	"sync": true, "load": true, "save": true, "send": true, "read": true, "write": true, "list": true, "find": true, "init": true, "exec": true,
	"eval": true, "lock": true, "pool": true, "conn": true, "addr": true, "port": true, "path": true, "dir": true, "env": true, "cfg": true,
	"cli": true, "api": true, "rpc": true, "mcp": true, "llm": true, "agy": true, "bot": true, "job": true, "log": true, "msg": true,
	"err": true, "ctx": true, "req": true, "res": true, "srv": true, "svc": true, "db": true, "tx": true, "id": true, "key": true,
	"val": true, "map": true, "set": true, "get": true, "add": true, "del": true, "put": true, "new": true, "old": true, "raw": true,
	"max": true, "min": true, "sum": true, "avg": true, "cnt": true, "idx": true, "len": true, "pos": true, "end": true, "top": true,
	"url": true, "uri": true, "jwt": true, "tls": true, "ssh": true, "dns": true, "csv": true, "xml": true, "pdf": true, "svg": true,
	"png": true, "cmd": true, "pkg": true, "store": true, "client": true, "server": true, "handler": true, "parser": true, "runner": true, "helper": true,
	"config": true, "reader": true, "writer": true, "loader": true, "sender": true, "worker": true, "router": true, "mapper": true, "filter": true, "format": true,
	"render": true, "report": true, "metrics": true, "events": true, "routes": true, "errors": true, "models": true, "fields": true, "tokens": true, "token": true,
	"schema": true, "bridge": true, "policy": true, "budget": true, "ledger": true, "status": true, "health": true, "backup": true, "export": true, "import": true,
	"search": true, "update": true, "delete": true, "create": true, "verify": true, "encode": true, "decode": true, "notify": true, "stream": true, "socket": true,
	"cache": true, "queue": true, "retry": true, "timer": true, "watch": true, "probe": true, "bench": true, "trace": true, "audit": true, "guard": true,
	"limit": true, "quota": true, "claim": true, "grant": true, "scope": true, "state": true, "graph": true, "index": true, "table": true, "query": true,
	"patch": true, "merge": true, "split": true, "clone": true, "fetch": true, "flush": true, "close": true, "start": true, "reset": true, "apply": true,
	"clean": true, "setup": true,
}

func applyGoQuality(rep *model.Report, goRes lang.GoResult) {
	rep.QualityFindings = append(rep.QualityFindings, goRes.QualityFindings...)
	rep.FuncMetrics = append(rep.FuncMetrics, goRes.FuncMetrics...)
	rep.QualityFindings = append(rep.QualityFindings, fileHygieneFindings(rep.FileLOC)...)
	rep.FuncTail = computeFuncTail(rep.FuncMetrics)

	sort.Slice(rep.QualityFindings, func(i, j int) bool {
		a, b := rep.QualityFindings[i], rep.QualityFindings[j]
		if a.Rule != b.Rule {
			return a.Rule < b.Rule
		}
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Key < b.Key
	})
}

func computeFuncTail(metrics []model.FuncMetric) model.FuncTailStats {
	var locs []int
	for _, fm := range metrics {
		if fm.IsTest || fm.LOC <= 0 {
			continue
		}
		locs = append(locs, fm.LOC)
	}
	if len(locs) == 0 {
		return model.FuncTailStats{}
	}
	sort.Ints(locs)
	return model.FuncTailStats{
		Count: len(locs),
		P50:   nearestRank(locs, 0.50),
		P95:   nearestRank(locs, 0.95),
		P99:   nearestRank(locs, 0.99),
		Max:   locs[len(locs)-1],
	}
}

func nearestRank(sorted []int, percentile float64) int {
	n := len(sorted)
	idx := int(math.Ceil(percentile*float64(n))) - 1
	if idx < 0 {
		return sorted[0]
	}
	if idx >= n {
		return sorted[n-1]
	}
	return sorted[idx]
}

func fileHygieneFindings(fileLOC map[string]int) []model.QualityFinding {
	var out []model.QualityFinding
	byDir := map[string][]string{}
	for filePath := range fileLOC {
		if !strings.HasSuffix(filePath, ".go") {
			continue
		}
		base := path.Base(filePath)
		if junkDrawerFiles[base] {
			out = append(out, model.QualityFinding{
				Rule:    "file-hygiene",
				Key:     filePath,
				Target:  filePath,
				File:    filePath,
				Message: fmt.Sprintf("junk-drawer filename %s", base),
				Fix:     fmt.Sprintf("Rename %s after the domain responsibility it owns.", base),
			})
		}
		dir := path.Dir(filePath)
		byDir[dir] = append(byDir[dir], filePath)
	}
	for dir, paths := range byDir {
		out = append(out, dirMixedStyleFindings(dir, paths)...)
	}
	return out
}

func dirMixedStyleFindings(dir string, paths []string) []model.QualityFinding {
	if len(paths) < 2 {
		return nil
	}
	sort.Strings(paths)
	hasSnake := false
	var concatenated []string
	for _, filePath := range paths {
		stem := stripBuildTagSuffix(strings.TrimSuffix(path.Base(filePath), ".go"))
		if strings.Contains(stem, "_") {
			hasSnake = true
		} else if isConcatenatedMultiWord(stem) {
			concatenated = append(concatenated, filePath)
		}
	}
	if !hasSnake || len(concatenated) == 0 {
		return nil
	}
	var out []model.QualityFinding
	for _, filePath := range concatenated {
		base := path.Base(filePath)
		out = append(out, model.QualityFinding{
			Rule:    "file-hygiene",
			Key:     filePath + ":mixed-style",
			Target:  filePath,
			File:    filePath,
			Message: fmt.Sprintf("concatenated filename %s mixed with snake_case files in %s", base, dir),
			Fix:     fmt.Sprintf("Use snake_case consistently for multi-word filenames in %s.", dir),
		})
	}
	return out
}

func stripBuildTagSuffix(stem string) string {
	for {
		stripped := false
		for _, suffix := range buildTagSuffixes {
			if strings.HasSuffix(stem, suffix) && len(stem) > len(suffix) {
				stem = strings.TrimSuffix(stem, suffix)
				stripped = true
				break
			}
		}
		if !stripped {
			return stem
		}
	}
}

func isConcatenatedMultiWord(stem string) bool {
	if len(stem) < 5 || singleEnglishWords[stem] || compoundFileTokens[stem] {
		return false
	}
	for _, r := range stem {
		if r < 'a' || r > 'z' {
			return false
		}
	}
	return minCompoundTokens(stem) >= 2
}

func minCompoundTokens(stem string) int {
	n := len(stem)
	dp := make([]int, n+1)
	for i := 1; i <= n; i++ {
		if compoundFileTokens[stem[:i]] {
			dp[i] = 1
		}
	}
	for i := 2; i <= n; i++ {
		if dp[i] == 1 {
			continue
		}
		for j := 1; j < i; j++ {
			if dp[j] == 0 || !compoundFileTokens[stem[j:i]] {
				continue
			}
			if dp[i] == 0 || dp[j]+1 < dp[i] {
				dp[i] = dp[j] + 1
			}
		}
	}
	return dp[n]
}

func tokenizeTestName(name string) (words []string, maxRun int) {
	stripped := strings.TrimPrefix(name, "Test")
	if stripped == "" {
		return nil, 0
	}
	for _, seg := range strings.Split(stripped, "_") {
		if seg == "" {
			continue
		}
		segWords := splitCaseWords(seg)
		if len(segWords) > maxRun {
			maxRun = len(segWords)
		}
		words = append(words, segWords...)
	}
	return words, maxRun
}

func splitCaseWords(seg string) []string {
	runes := []rune(seg)
	var words []string
	start := 0
	for i := 1; i < len(runes); i++ {
		prev, cur := runes[i-1], runes[i]
		lowerToUpper := (unicode.IsLower(prev) || unicode.IsDigit(prev)) && unicode.IsUpper(cur)
		acronymEnd := i+1 < len(runes) && unicode.IsUpper(prev) && unicode.IsUpper(cur) && unicode.IsLower(runes[i+1])
		if lowerToUpper || acronymEnd {
			words = append(words, string(runes[start:i]))
			start = i
		}
	}
	return append(words, string(runes[start:]))
}

func evalTestName(fm model.FuncMetric, q config.Quality) (model.QualityFinding, bool) {
	words, maxRun := tokenizeTestName(fm.Name)
	var reasons []string
	if q.MaxTestChars > 0 && len(fm.Name) > q.MaxTestChars {
		reasons = append(reasons, fmt.Sprintf("%d chars (max %d)", len(fm.Name), q.MaxTestChars))
	}
	if q.MaxTestWords > 0 && len(words) > q.MaxTestWords {
		reasons = append(reasons, fmt.Sprintf("%d words after Test (max %d)", len(words), q.MaxTestWords))
	}
	if q.MaxTestRunWords > 0 && maxRun > q.MaxTestRunWords {
		reasons = append(reasons, fmt.Sprintf("%d-word run (max %d)", maxRun, q.MaxTestRunWords))
	}
	if len(reasons) == 0 {
		return model.QualityFinding{}, false
	}
	return model.QualityFinding{
		Rule:    "test-name",
		Key:     fm.Key,
		Target:  fm.Key,
		File:    fm.File,
		Line:    fm.Line,
		Message: fmt.Sprintf("test name %s is too verbose (%s)", fm.Name, strings.Join(reasons, ", ")),
		Fix:     "Use concise Test<Subject>_<Behavior> naming and group cases in table-driven t.Run subtests.",
	}, true
}

type qualityEmitter struct {
	cfg config.Config
	out []model.Violation
}

func (e *qualityEmitter) add(rule, target, file string, line int, msg, fix string, bVal, hVal int) {
	mode := e.cfg.Quality.RuleMode(rule)
	if mode == "off" || e.cfg.IsWaived(rule, target) {
		return
	}
	e.out = append(e.out, model.Violation{
		Rule:     rule,
		Severity: mode,
		Target:   target,
		File:     file,
		Line:     line,
		Message:  msg,
		Fix:      fix,
		Base:     bVal,
		Head:     hVal,
	})
}

func qualityScanViolations(rep model.Report, cfg config.Config) []model.Violation {
	emit := &qualityEmitter{cfg: cfg}
	for _, f := range rep.QualityFindings {
		emit.add(f.Rule, f.Target, f.File, f.Line, f.Message, f.Fix, 0, 1)
	}
	for _, fm := range rep.FuncMetrics {
		if fm.IsTest {
			if finding, bad := evalTestName(fm, cfg.Quality); bad {
				emit.add(finding.Rule, finding.Target, finding.File, finding.Line, finding.Message, finding.Fix, 0, len(fm.Name))
			}
			continue
		}
		if cfg.Quality.MaxCognitive > 0 && fm.Cognitive > cfg.Quality.MaxCognitive {
			emit.add("func-complexity", fm.Key, fm.File, fm.Line,
				fmt.Sprintf("%s has cognitive complexity %d (max %d)", fm.Name, fm.Cognitive, cfg.Quality.MaxCognitive),
				fmt.Sprintf("Flatten nesting or extract cohesive helpers from %s.", fm.Name),
				0, fm.Cognitive)
		}
		if cfg.Quality.MaxParams > 0 && fm.Params > cfg.Quality.MaxParams {
			emit.add("func-params", fm.Key, fm.File, fm.Line,
				fmt.Sprintf("%s has %d parameters (max %d)", fm.Name, fm.Params, cfg.Quality.MaxParams),
				fmt.Sprintf("Group related parameters of %s into an options or request struct.", fm.Name),
				0, fm.Params)
		}
	}
	return emit.out
}

func qualityDiffViolations(base, head model.Report, cfg config.Config) []model.Violation {
	emit := &qualityEmitter{cfg: cfg}
	diffQualityFindings(base.QualityFindings, head.QualityFindings, emit)
	diffFuncMetrics(base.FuncMetrics, head.FuncMetrics, cfg.Quality, emit)
	diffFuncTail(base.FuncTail, head.FuncTail, cfg.Quality.TailMinFuncs, emit)
	return emit.out
}

func diffQualityFindings(baseFindings, headFindings []model.QualityFinding, emit *qualityEmitter) {
	baseCounts := map[string]int{}
	for _, f := range baseFindings {
		baseCounts[f.Rule+"\x00"+f.Key]++
	}
	seenCounts := map[string]int{}
	for _, f := range headFindings {
		id := f.Rule + "\x00" + f.Key
		seenCounts[id]++
		if seenCounts[id] > baseCounts[id] {
			emit.add(f.Rule, f.Target, f.File, f.Line, f.Message, f.Fix, baseCounts[id], seenCounts[id])
		}
	}
}

func diffFuncMetrics(baseMetrics, headMetrics []model.FuncMetric, q config.Quality, emit *qualityEmitter) {
	baseFuncs := map[string]model.FuncMetric{}
	baseBadTests := map[string]bool{}
	for _, fm := range baseMetrics {
		if fm.IsTest {
			if _, bad := evalTestName(fm, q); bad {
				baseBadTests[fm.Key] = true
			}
			continue
		}
		baseFuncs[fm.Key] = fm
	}
	for _, fm := range headMetrics {
		if fm.IsTest {
			if !baseBadTests[fm.Key] {
				if finding, bad := evalTestName(fm, q); bad {
					emit.add(finding.Rule, finding.Target, finding.File, finding.Line, finding.Message, finding.Fix, 0, len(fm.Name))
				}
			}
			continue
		}
		prev, existed := baseFuncs[fm.Key]
		diffSingleProdFunc(prev, existed, fm, q, emit)
	}
}

func diffSingleProdFunc(prev model.FuncMetric, existed bool, fm model.FuncMetric, q config.Quality, emit *qualityEmitter) {
	if q.MaxCognitive > 0 && fm.Cognitive > q.MaxCognitive && (!existed || fm.Cognitive > prev.Cognitive) {
		msg := fmt.Sprintf("new func %s has cognitive complexity %d (max %d)", fm.Name, fm.Cognitive, q.MaxCognitive)
		if existed {
			msg = fmt.Sprintf("%s cognitive complexity grew %d -> %d (max %d)", fm.Name, prev.Cognitive, fm.Cognitive, q.MaxCognitive)
		}
		emit.add("func-complexity", fm.Key, fm.File, fm.Line, msg,
			fmt.Sprintf("Flatten nesting or extract cohesive helpers from %s.", fm.Name), prev.Cognitive, fm.Cognitive)
	}
	if q.MaxParams > 0 && fm.Params > q.MaxParams && (!existed || fm.Params > prev.Params) {
		msg := fmt.Sprintf("new func %s has %d parameters (max %d)", fm.Name, fm.Params, q.MaxParams)
		if existed {
			msg = fmt.Sprintf("%s parameters grew %d -> %d (max %d)", fm.Name, prev.Params, fm.Params, q.MaxParams)
		}
		emit.add("func-params", fm.Key, fm.File, fm.Line, msg,
			fmt.Sprintf("Group related parameters of %s into an options or request struct.", fm.Name), prev.Params, fm.Params)
	}
	if !existed && q.NewFuncLOC > 0 && fm.LOC > q.NewFuncLOC {
		emit.add("func-tail", fm.Key, fm.File, fm.Line,
			fmt.Sprintf("new func %s is %d LOC (max %d)", fm.Name, fm.LOC, q.NewFuncLOC),
			fmt.Sprintf("Decompose %s into smaller focused functions <= %d LOC.", fm.Name, q.NewFuncLOC),
			0, fm.LOC)
	}
}

func diffFuncTail(baseTail, headTail model.FuncTailStats, minFuncs int, emit *qualityEmitter) {
	if minFuncs <= 0 || baseTail.Count < minFuncs || headTail.Count < minFuncs {
		return
	}
	if headTail.P95 > baseTail.P95 {
		emit.add("func-tail", "repo:p95", "", 0,
			fmt.Sprintf("repo func LOC p95 grew %d -> %d", baseTail.P95, headTail.P95),
			"Shorten long functions so the repository p95 function length does not grow.",
			baseTail.P95, headTail.P95)
	}
	if headTail.P99 > baseTail.P99 {
		emit.add("func-tail", "repo:p99", "", 0,
			fmt.Sprintf("repo func LOC p99 grew %d -> %d", baseTail.P99, headTail.P99),
			"Shorten outlier functions so the repository p99 function length does not grow.",
			baseTail.P99, headTail.P99)
	}
}
