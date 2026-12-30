package analyze

import (
	"path"
	"sort"
	"strings"

	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/lang"
	"github.com/veleno-dev/ratchet/internal/model"
)

func isTestHelperDir(relDir string) bool {
	if relDir == "" {
		return false
	}
	for _, seg := range strings.Split(strings.ToLower(relDir), "/") {
		if strings.HasSuffix(seg, "test") || strings.HasSuffix(seg, "tests") ||
			strings.Contains(seg, "testutil") || strings.Contains(seg, "testkit") ||
			strings.Contains(seg, "testhelper") || seg == "testing" {
			return true
		}
	}
	return false
}

func isTestHelperFile(p string) bool {
	base := strings.ToLower(path.Base(p))
	return base == "testing.ts" || base == "testing.tsx" || base == "testing.py"
}

func Analyze(files []model.SourceFile, cfg config.Config) model.Report {
	rep := model.Report{
		ProdLOCByLang: map[model.Lang]int{},
		CmdBins:       map[string]int{},
		DirLOC:        map[string]int{},
		FileLOC:       map[string]int{},
	}

	allDirs := map[string]bool{}
	seenImportViol := map[string]bool{}
	checkImport := func(fromFile, imp, targetDir string) {
		for _, rule := range cfg.ForbidImports {
			if !config.MatchGlob(rule.From, fromFile) {
				continue
			}
			matched := config.MatchGlob(rule.To, imp) ||
				(targetDir != "" && config.MatchGlob(rule.To, targetDir))
			if !matched {
				continue
			}
			shown := imp
			if targetDir != "" && config.MatchGlob(rule.To, targetDir) {
				shown = targetDir
			}
			key := fromFile + " -> " + shown
			if seenImportViol[key] {
				continue
			}
			seenImportViol[key] = true
			rep.ForbiddenImports = append(rep.ForbiddenImports, model.ImportViolation{
				Key:    key,
				From:   fromFile,
				Import: shown,
				Rule:   rule.From + " !-> " + rule.To,
				Reason: rule.Reason,
			})
		}
	}

	state := &mergeState{rep: &rep, cfg: cfg, allDirs: allDirs, checkImport: checkImport}
	var allResults []lang.Result
	for _, analyzer := range lang.Analyzers() {
		res := analyzer.Analyze(files, cfg)
		allResults = append(allResults, res)
		rep.FuncMetrics = append(rep.FuncMetrics, res.Funcs...)
		rep.QualityFindings = append(rep.QualityFindings, res.QualityFindings...)
		if res.Go != nil {
			state.mergeGo(*res.Go)
		} else if len(res.Files) > 0 {
			state.mergeScript(res.Files, res.Lang)
		}
	}

	if clones := lang.DetectClones(allResults, cfg.Quality.CloneMinTokens); len(clones) > 0 {
		rep.QualityFindings = append(rep.QualityFindings, clones...)
	}
	rep.QualityFindings = append(rep.QualityFindings, fileHygieneFindings(rep.FileLOC)...)
	sortQualityFindings(rep.QualityFindings)
	rep.FuncTail = computeFuncTail(rep.FuncMetrics)
	rep.NearDuplicates = detectNearDuplicates(files, cfg)

	sortReport(&rep, allDirs)
	return rep
}

type parallelCandidate struct {
	name     string
	file     string
	loc      int
	prodRefs int
	methods  map[string]bool
	relates  func(other string) bool
}

func detectParallels(dir string, l model.Lang, list []parallelCandidate, parallelLOC int) []model.ParallelPair {
	sort.Slice(list, func(i, j int) bool {
		if list[i].name != list[j].name {
			return list[i].name < list[j].name
		}
		return list[i].file < list[j].file
	})
	var out []model.ParallelPair
	for i := 0; i < len(list); i++ {
		a := list[i]
		if len(a.methods) < 5 || a.loc < parallelLOC {
			continue
		}
		for j := i + 1; j < len(list); j++ {
			if pair, ok := matchParallelPair(dir, l, a, list[j], parallelLOC); ok {
				out = append(out, pair)
			}
		}
	}
	return out
}

func matchParallelPair(dir string, l model.Lang, a, b parallelCandidate, parallelLOC int) (model.ParallelPair, bool) {
	if a.name == b.name || len(b.methods) < 5 || b.loc < parallelLOC {
		return model.ParallelPair{}, false
	}
	if a.relates(b.name) || b.relates(a.name) {
		return model.ParallelPair{}, false
	}
	shared := sharedMethodCount(a.methods, b.methods)
	minLen := minInt(len(a.methods), len(b.methods))
	minShared := 12
	if a.prodRefs == 0 || b.prodRefs == 0 {
		minShared = 5
	}
	if shared < minShared || float64(shared)/float64(minLen) < 0.60 {
		return model.ParallelPair{}, false
	}
	return model.ParallelPair{
		Key:      dir + ":" + a.name + "<->" + b.name,
		Dir:      dir,
		Lang:     l,
		A:        a.name,
		B:        b.name,
		Shared:   shared,
		ALOC:     a.loc,
		BLOC:     b.loc,
		AProdRef: a.prodRefs,
		BProdRef: b.prodRefs,
	}, true
}

type mergeState struct {
	rep         *model.Report
	cfg         config.Config
	allDirs     map[string]bool
	checkImport func(string, string, string)
}

func (s *mergeState) mergeGo(goRes lang.GoResult) {
	rep := s.rep
	rep.FileCount += goRes.FileCount
	rep.ProdLOC += goRes.ProdLOC
	rep.TestLOC += goRes.TestLOC
	if goRes.ProdLOC > 0 {
		rep.ProdLOCByLang[model.LangGo] += goRes.ProdLOC
	}
	for bin, loc := range goRes.CmdBins {
		rep.CmdBins[bin] = loc
	}
	for dir, loc := range goRes.DirLOC {
		rep.DirLOC[dir] += loc
		s.allDirs[dir] = true
	}
	for f, loc := range goRes.FileLOC {
		rep.FileLOC[f] = loc
		if capLOC := s.cfg.Caps.FileLOCFor(f); capLOC > 0 && loc > capLOC {
			rep.BigFiles = append(rep.BigFiles, model.FileSize{Path: f, Lang: model.LangGo, LOC: loc})
		}
	}
	for _, edge := range goRes.ImportEdges {
		s.checkImport(edge.FromFile, edge.ImportPath, edge.TargetDir)
	}
	applyGoCoupling(rep, goRes, s.cfg)
	recordGoRefFacts(rep, goRes)
	collectGoReachability(rep, goRes)
	s.classifyGoTypes(goRes)
}

func (s *mergeState) classifyGoTypes(goRes lang.GoResult) {
	rep := s.rep
	caps := s.cfg.Caps
	byPkg := map[string][]parallelCandidate{}
	for _, ts := range goRes.Types {
		if !ts.IsConcrete {
			continue
		}
		pkg := ts.Pkg
		name := ts.Name
		byPkg[pkg] = append(byPkg[pkg], parallelCandidate{
			name:     name,
			file:     ts.DefFile,
			loc:      ts.LOC,
			prodRefs: ts.ProdRefs,
			methods:  ts.Methods,
			relates:  func(other string) bool { return goRes.Delegates[pkg+"."+name][other] },
		})
		summary := model.TypeSummary{
			Key: pkg + "." + name, Pkg: pkg, Dir: ts.Dir, File: ts.DefFile,
			Name: name, Lang: model.LangGo, IsMain: ts.IsMain,
			Methods: len(ts.Methods), Files: len(ts.Files), LOC: ts.LOC,
			ProdRefs: ts.ProdRefs, TestRefs: ts.TestRefs,
		}
		if isGoGodType(ts, caps) {
			rep.GodTypes = append(rep.GodTypes, summary)
		}
		if isGoTestOnlyType(ts, caps) {
			rep.TestOnlyTypes = append(rep.TestOnlyTypes, summary)
		}
	}
	for pkg, list := range byPkg {
		rep.Parallels = append(rep.Parallels, detectParallels(goRes.ProdPkgs[pkg], model.LangGo, list, caps.ParallelLOC)...)
	}
}

func isGoGodType(ts *lang.GoType, caps config.Caps) bool {
	return (ts.IsMain && len(ts.Methods) >= caps.CmdMethods) ||
		(len(ts.Methods) >= caps.GodMethods && len(ts.Files) >= caps.GodFiles) ||
		len(ts.Methods) >= caps.GodMethods*2
}

func isGoTestOnlyType(ts *lang.GoType, caps config.Caps) bool {
	return !ts.IsMain && !isTestHelperDir(ts.Dir) && ts.ProdRefs == 0 && ts.TestRefs > 0 &&
		len(ts.Methods) >= 3 && ts.LOC >= caps.TestOnlyLOC
}

func collectGoReachability(rep *model.Report, goRes lang.GoResult) {
	reachable := map[string]bool{}
	var queue []string
	for mp := range goRes.MainPkgs {
		reachable[mp] = true
		queue = append(queue, mp)
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for imp := range goRes.ImportsGraph[cur] {
			if _, ok := goRes.ProdPkgs[imp]; ok && !reachable[imp] {
				reachable[imp] = true
				queue = append(queue, imp)
			}
		}
	}
	for pkgPath, relDir := range goRes.ProdPkgs {
		if relDir == "internal" || strings.HasPrefix(relDir, "internal/") || strings.Contains(relDir, "/internal/") {
			rep.InternalPkgs = append(rep.InternalPkgs, relDir)
			if len(goRes.MainPkgs) > 0 && !reachable[pkgPath] && !isTestHelperDir(relDir) {
				rep.UnwiredPkgs = append(rep.UnwiredPkgs, relDir)
			}
		}
	}
}

type scriptSymbolRefs struct {
	prodFiles map[string]map[string]bool
	testRefs  map[string]int
}

func (s *mergeState) mergeScript(facts []model.FileFact, l model.Lang) {
	refs := s.accumulateScriptFacts(facts, l)
	recordScriptFileRefs(s.rep, facts)
	s.classifyScriptTypes(facts, l, refs)
}

func (s *mergeState) accumulateScriptFacts(facts []model.FileFact, l model.Lang) scriptSymbolRefs {
	rep := s.rep
	refs := scriptSymbolRefs{
		prodFiles: map[string]map[string]bool{},
		testRefs:  map[string]int{},
	}
	for _, ff := range facts {
		rep.FileCount++
		if ff.IsTest {
			rep.TestLOC += ff.LOC
			for sym, cnt := range ff.IdentRefs {
				refs.testRefs[sym] += cnt
			}
			continue
		}
		rep.ProdLOC += ff.LOC
		rep.ProdLOCByLang[l] += ff.LOC
		rep.DirLOC[ff.Dir] += ff.LOC
		rep.FileLOC[ff.Path] = ff.LOC
		s.allDirs[ff.Dir] = true
		if capLOC := s.cfg.Caps.FileLOCFor(ff.Path); capLOC > 0 && ff.LOC > capLOC {
			rep.BigFiles = append(rep.BigFiles, model.FileSize{Path: ff.Path, Lang: l, LOC: ff.LOC})
		}
		for _, imp := range ff.Imports {
			s.checkImport(ff.Path, imp, "")
		}
		recordScriptProdFiles(refs.prodFiles, ff)
	}
	return refs
}

func recordScriptProdFiles(prodFiles map[string]map[string]bool, ff model.FileFact) {
	for sym := range ff.IdentRefs {
		if prodFiles[sym] == nil {
			prodFiles[sym] = map[string]bool{}
		}
		prodFiles[sym][ff.Path] = true
	}
}

func (s *mergeState) classifyScriptTypes(facts []model.FileFact, l model.Lang, refs scriptSymbolRefs) {
	rep := s.rep
	caps := s.cfg.Caps
	byDir := map[string][]parallelCandidate{}
	for _, ff := range facts {
		if ff.IsTest {
			continue
		}
		for _, tf := range ff.Types {
			cand, summary := buildScriptTypeSummary(ff, tf, l, refs)
			byDir[tf.Dir] = append(byDir[tf.Dir], cand)
			recordScriptTypeRef(rep, summary)
			if len(cand.methods) >= caps.GodMethods {
				rep.GodTypes = append(rep.GodTypes, summary)
			}
			if isScriptTestOnlyType(tf, summary, caps) {
				rep.TestOnlyTypes = append(rep.TestOnlyTypes, summary)
			}
		}
	}
	for dir, list := range byDir {
		rep.Parallels = append(rep.Parallels, detectParallels(dir, l, list, caps.ParallelLOC)...)
	}
}

func isScriptTestOnlyType(tf model.TypeFact, summary model.TypeSummary, caps config.Caps) bool {
	return !isTestHelperDir(tf.Dir) && !isTestHelperFile(tf.DefFile) &&
		summary.ProdRefs == 0 && summary.TestRefs > 0 && summary.Methods >= 3 && tf.LOC >= caps.TestOnlyLOC
}

func buildScriptTypeSummary(ff model.FileFact, tf model.TypeFact, l model.Lang, refs scriptSymbolRefs) (parallelCandidate, model.TypeSummary) {
	mset := stringSet(tf.Methods)
	bset := stringSet(tf.BodyRefs)
	otherProd := countScriptOtherProdRefs(ff, tf.Name, refs.prodFiles)
	testRefs := refs.testRefs[tf.Name]
	cand := parallelCandidate{
		name:     tf.Name,
		file:     tf.DefFile,
		loc:      tf.LOC,
		prodRefs: otherProd,
		methods:  mset,
		relates:  func(other string) bool { return bset[other] },
	}
	summary := model.TypeSummary{
		Key: tf.DefFile + ":" + tf.Name, Pkg: tf.Dir, Dir: tf.Dir, File: tf.DefFile,
		Name: tf.Name, Lang: l, Methods: len(mset), Files: 1, LOC: tf.LOC,
		ProdRefs: otherProd, TestRefs: testRefs,
	}
	return cand, summary
}

func countScriptOtherProdRefs(ff model.FileFact, typeName string, prodFiles map[string]map[string]bool) int {
	otherProd := 0
	for p := range prodFiles[typeName] {
		if p != ff.Path {
			otherProd++
		}
	}
	if ff.IdentRefs[typeName] > 1 {
		otherProd += ff.IdentRefs[typeName] - 1
	}
	return otherProd
}

func stringSet(items []string) map[string]bool {
	out := make(map[string]bool, len(items))
	for _, item := range items {
		out[item] = true
	}
	return out
}

func sortReport(rep *model.Report, allDirs map[string]bool) {
	for d := range allDirs {
		rep.AllDirs = append(rep.AllDirs, d)
	}
	sort.Strings(rep.AllDirs)
	sort.Strings(rep.InternalPkgs)
	sort.Strings(rep.UnwiredPkgs)
	sort.Slice(rep.BigFiles, func(i, j int) bool {
		if rep.BigFiles[i].LOC != rep.BigFiles[j].LOC {
			return rep.BigFiles[i].LOC > rep.BigFiles[j].LOC
		}
		return rep.BigFiles[i].Path < rep.BigFiles[j].Path
	})
	sort.Slice(rep.GodTypes, func(i, j int) bool {
		if rep.GodTypes[i].Methods != rep.GodTypes[j].Methods {
			return rep.GodTypes[i].Methods > rep.GodTypes[j].Methods
		}
		if rep.GodTypes[i].LOC != rep.GodTypes[j].LOC {
			return rep.GodTypes[i].LOC > rep.GodTypes[j].LOC
		}
		return rep.GodTypes[i].Key < rep.GodTypes[j].Key
	})
	sort.Slice(rep.TestOnlyTypes, func(i, j int) bool {
		if rep.TestOnlyTypes[i].LOC != rep.TestOnlyTypes[j].LOC {
			return rep.TestOnlyTypes[i].LOC > rep.TestOnlyTypes[j].LOC
		}
		return rep.TestOnlyTypes[i].Key < rep.TestOnlyTypes[j].Key
	})
	sort.Slice(rep.Parallels, func(i, j int) bool {
		if rep.Parallels[i].Shared != rep.Parallels[j].Shared {
			return rep.Parallels[i].Shared > rep.Parallels[j].Shared
		}
		return rep.Parallels[i].Key < rep.Parallels[j].Key
	})
	sort.Slice(rep.ForbiddenImports, func(i, j int) bool {
		return rep.ForbiddenImports[i].Key < rep.ForbiddenImports[j].Key
	})
}

func sharedMethodCount(a, b map[string]bool) int {
	n := 0
	for m := range a {
		if b[m] {
			n++
		}
	}
	return n
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
