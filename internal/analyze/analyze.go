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
	caps := cfg.Caps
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

	// 1. Go extraction
	goRes := lang.ExtractGo(files)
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
		allDirs[dir] = true
	}
	for f, loc := range goRes.FileLOC {
		rep.FileLOC[f] = loc
		if caps.FileLOC > 0 && loc > caps.FileLOC {
			rep.BigFiles = append(rep.BigFiles, model.FileSize{Path: f, Lang: model.LangGo, LOC: loc})
		}
	}
	for _, edge := range goRes.ImportEdges {
		checkImport(edge.FromFile, edge.ImportPath, edge.TargetDir)
	}
	applyGoQuality(&rep, goRes)
	applyGoCoupling(&rep, goRes, files, cfg)
	recordGoRefFacts(&rep, goRes)

	// Go reachability from main packages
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

	// Go god types, test-only types, parallel impls
	goByPkg := map[string][]*lang.GoType{}
	for _, ts := range goRes.Types {
		if !ts.IsConcrete {
			continue
		}
		goByPkg[ts.Pkg] = append(goByPkg[ts.Pkg], ts)
		summary := model.TypeSummary{
			Key:      ts.Pkg + "." + ts.Name,
			Pkg:      ts.Pkg,
			Dir:      ts.Dir,
			File:     ts.DefFile,
			Name:     ts.Name,
			Lang:     model.LangGo,
			IsMain:   ts.IsMain,
			Methods:  len(ts.Methods),
			Files:    len(ts.Files),
			LOC:      ts.LOC,
			ProdRefs: ts.ProdRefs,
			TestRefs: ts.TestRefs,
		}
		if (ts.IsMain && len(ts.Methods) >= caps.CmdMethods) ||
			(len(ts.Methods) >= caps.GodMethods && len(ts.Files) >= caps.GodFiles) ||
			len(ts.Methods) >= caps.GodMethods*2 {
			rep.GodTypes = append(rep.GodTypes, summary)
		}
		if !ts.IsMain && !isTestHelperDir(ts.Dir) && ts.ProdRefs == 0 && ts.TestRefs > 0 &&
			len(ts.Methods) >= 3 && ts.LOC >= caps.TestOnlyLOC {
			rep.TestOnlyTypes = append(rep.TestOnlyTypes, summary)
		}
	}
	for pkg, list := range goByPkg {
		sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
		for i := 0; i < len(list); i++ {
			a := list[i]
			if len(a.Methods) < 5 || a.LOC < caps.ParallelLOC {
				continue
			}
			for j := i + 1; j < len(list); j++ {
				b := list[j]
				if len(b.Methods) < 5 || b.LOC < caps.ParallelLOC {
					continue
				}
				if goRes.Delegates[pkg+"."+a.Name][b.Name] || goRes.Delegates[pkg+"."+b.Name][a.Name] {
					continue
				}
				shared := sharedMethodCount(a.Methods, b.Methods)
				minLen := minInt(len(a.Methods), len(b.Methods))
				minShared := 12
				if a.ProdRefs == 0 || b.ProdRefs == 0 {
					minShared = 5
				}
				if shared >= minShared && float64(shared)/float64(minLen) >= 0.60 {
					dir := goRes.ProdPkgs[pkg]
					rep.Parallels = append(rep.Parallels, model.ParallelPair{
						Key:      dir + ":" + a.Name + "<->" + b.Name,
						Dir:      dir,
						Lang:     model.LangGo,
						A:        a.Name,
						B:        b.Name,
						Shared:   shared,
						ALOC:     a.LOC,
						BLOC:     b.LOC,
						AProdRef: a.ProdRefs,
						BProdRef: b.ProdRefs,
					})
				}
			}
		}
	}

	// 2. Python & TypeScript extraction (unified cross-file analysis)
	analyzeScriptLang := func(facts []model.FileFact, l model.Lang) {
		if len(facts) == 0 {
			return
		}
		// Build global symbol reference counts per file (prod vs test)
		prodFilesWithSym := map[string]map[string]bool{} // sym -> set of prod file paths
		testFilesWithSym := map[string]int{}             // sym -> count of test refs
		for _, ff := range facts {
			rep.FileCount++
			if ff.IsTest {
				rep.TestLOC += ff.LOC
				for sym, cnt := range ff.IdentRefs {
					testFilesWithSym[sym] += cnt
				}
				continue
			}
			rep.ProdLOC += ff.LOC
			rep.ProdLOCByLang[l] += ff.LOC
			rep.DirLOC[ff.Dir] += ff.LOC
			rep.FileLOC[ff.Path] = ff.LOC
			allDirs[ff.Dir] = true
			if caps.FileLOC > 0 && ff.LOC > caps.FileLOC {
				rep.BigFiles = append(rep.BigFiles, model.FileSize{Path: ff.Path, Lang: l, LOC: ff.LOC})
			}
			for _, imp := range ff.Imports {
				checkImport(ff.Path, imp, "")
			}
			for sym := range ff.IdentRefs {
				if prodFilesWithSym[sym] == nil {
					prodFilesWithSym[sym] = map[string]bool{}
				}
				prodFilesWithSym[sym][ff.Path] = true
			}
		}

		type scriptType struct {
			fact     model.TypeFact
			methods  map[string]bool
			bodyRefs map[string]bool
			prodRefs int
			testRefs int
		}
		byDir := map[string][]*scriptType{}
		recordScriptFileRefs(&rep, facts)
		for _, ff := range facts {
			if ff.IsTest {
				continue
			}
			for _, tf := range ff.Types {
				mset := map[string]bool{}
				for _, m := range tf.Methods {
					mset[m] = true
				}
				bset := map[string]bool{}
				for _, r := range tf.BodyRefs {
					bset[r] = true
				}
				// Count prod references in OTHER prod files (and other places in same file outside class?
				// Other prod files + same-file outside class is safest: if another prod file mentions it, it's used.)
				otherProd := 0
				for p := range prodFilesWithSym[tf.Name] {
					if p != ff.Path {
						otherProd++
					}
				}
				// Also check if instantiated in same file outside its own declaration (e.g. main.py handler)
				if ff.IdentRefs[tf.Name] > 1 {
					// Count extra occurrences beyond the single `class Name` token
					otherProd += ff.IdentRefs[tf.Name] - 1
				}
				testRefs := testFilesWithSym[tf.Name]
				st := &scriptType{
					fact:     tf,
					methods:  mset,
					bodyRefs: bset,
					prodRefs: otherProd,
					testRefs: testRefs,
				}
				byDir[tf.Dir] = append(byDir[tf.Dir], st)

				summary := model.TypeSummary{
					Key:      tf.DefFile + ":" + tf.Name,
					Pkg:      tf.Dir,
					Dir:      tf.Dir,
					File:     tf.DefFile,
					Name:     tf.Name,
					Lang:     l,
					Methods:  len(mset),
					Files:    1,
					LOC:      tf.LOC,
					ProdRefs: otherProd,
					TestRefs: testRefs,
				}
				recordScriptTypeRef(&rep, summary)
				if len(mset) >= caps.GodMethods {
					rep.GodTypes = append(rep.GodTypes, summary)
				}
				if !isTestHelperDir(tf.Dir) && !isTestHelperFile(tf.DefFile) &&
					otherProd == 0 && testRefs > 0 && len(mset) >= 3 && tf.LOC >= caps.TestOnlyLOC {
					rep.TestOnlyTypes = append(rep.TestOnlyTypes, summary)
				}
			}
		}

		for dir, list := range byDir {
			sort.Slice(list, func(i, j int) bool {
				if list[i].fact.Name != list[j].fact.Name {
					return list[i].fact.Name < list[j].fact.Name
				}
				return list[i].fact.DefFile < list[j].fact.DefFile
			})
			for i := 0; i < len(list); i++ {
				a := list[i]
				if len(a.methods) < 5 || a.fact.LOC < caps.ParallelLOC {
					continue
				}
				for j := i + 1; j < len(list); j++ {
					b := list[j]
					if a.fact.Name == b.fact.Name {
						continue
					}
					if len(b.methods) < 5 || b.fact.LOC < caps.ParallelLOC {
						continue
					}
					if a.bodyRefs[b.fact.Name] || b.bodyRefs[a.fact.Name] {
						continue
					}
					shared := sharedMethodCount(a.methods, b.methods)
					minLen := minInt(len(a.methods), len(b.methods))
					minShared := 12
					if a.prodRefs == 0 || b.prodRefs == 0 {
						minShared = 5
					}
					if shared >= minShared && float64(shared)/float64(minLen) >= 0.60 {
						rep.Parallels = append(rep.Parallels, model.ParallelPair{
							Key:      dir + ":" + a.fact.Name + "<->" + b.fact.Name,
							Dir:      dir,
							Lang:     l,
							A:        a.fact.Name,
							B:        b.fact.Name,
							Shared:   shared,
							ALOC:     a.fact.LOC,
							BLOC:     b.fact.LOC,
							AProdRef: a.prodRefs,
							BProdRef: b.prodRefs,
						})
					}
				}
			}
		}
	}

	analyzeScriptLang(lang.ExtractPy(files), model.LangPy)
	analyzeScriptLang(lang.ExtractTS(files), model.LangTS)
	analyzeScriptLang(lang.ExtractGD(files), model.LangGD)
	analyzeScriptLang(lang.ExtractCPP(files), model.LangCPP)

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

	return rep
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
