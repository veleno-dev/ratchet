package analyze

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/lang"
	"github.com/veleno-dev/ratchet/internal/model"
)

func recordGoRefFacts(rep *model.Report, goRes lang.GoResult) {
	if rep.TypeRefs == nil {
		rep.TypeRefs = map[string]model.TypeRefStat{}
	}
	if rep.FileRefs == nil {
		rep.FileRefs = map[string]int{}
	}
	for _, typeInfo := range goRes.Types {
		if !typeInfo.IsConcrete || typeInfo.IsMain {
			continue
		}
		key := typeInfo.Pkg + "." + typeInfo.Name
		rep.TypeRefs[key] = model.TypeRefStat{
			Key:      key,
			Name:     typeInfo.Name,
			File:     typeInfo.DefFile,
			ProdRefs: typeInfo.ProdRefs,
			LOC:      typeInfo.LOC,
		}
	}
	for filePath, count := range goRes.FileInboundRefs {
		rep.FileRefs[filePath] = count
	}
	recordGoDirEdges(rep, goRes.ImportEdges, goRes.ProdPkgs)
	recordGoFileEdges(rep, goRes.PkgFileGraph)
}

func recordGoDirEdges(rep *model.Report, edges []lang.GoImportEdge, prodPkgs map[string]string) {
	for _, edge := range edges {
		targetDir, ok := prodPkgs[edge.ImportPath]
		if !ok {
			continue
		}
		fromDir := cleanDir(edge.FromFile)
		toDir := path.Clean(targetDir)
		if toDir == fromDir {
			continue
		}
		addDirImportEdge(rep, fromDir, toDir)
	}
}

func recordGoFileEdges(rep *model.Report, pkgGraph map[string]map[string][]string) {
	for _, neighbors := range pkgGraph {
		for fileA, list := range neighbors {
			for _, fileB := range list {
				if fileA != fileB {
					addFileCodeEdge(rep, fileA, fileB)
				}
			}
		}
	}
}

func recordScriptTypeRef(rep *model.Report, summary model.TypeSummary) {
	if rep.TypeRefs == nil {
		rep.TypeRefs = map[string]model.TypeRefStat{}
	}
	rep.TypeRefs[summary.Key] = model.TypeRefStat{
		Key:      summary.Key,
		Name:     summary.Name,
		File:     summary.File,
		ProdRefs: summary.ProdRefs,
		LOC:      summary.LOC,
	}
}

type scriptFileIndex struct {
	byPath     map[string]string
	byStem     map[string]string
	byDirIndex map[string]string
}

func buildScriptFileIndex(rep *model.Report, facts []model.FileFact) scriptFileIndex {
	idx := scriptFileIndex{
		byPath:     map[string]string{},
		byStem:     map[string]string{},
		byDirIndex: map[string]string{},
	}
	for _, fact := range facts {
		if fact.IsTest {
			continue
		}
		cleaned := path.Clean(fact.Path)
		idx.byPath[cleaned] = fact.Path
		stem := strings.TrimSuffix(cleaned, path.Ext(cleaned))
		if _, exists := idx.byStem[stem]; !exists {
			idx.byStem[stem] = fact.Path
		}
		base := path.Base(stem)
		if base == "index" || base == "__init__" {
			dir := cleanDir(cleaned)
			if _, exists := idx.byDirIndex[dir]; !exists {
				idx.byDirIndex[dir] = fact.Path
			}
		}
		if _, exists := rep.FileRefs[fact.Path]; !exists {
			rep.FileRefs[fact.Path] = 0
		}
	}
	return idx
}

func recordScriptFileRefs(rep *model.Report, facts []model.FileFact) {
	if rep.FileRefs == nil {
		rep.FileRefs = map[string]int{}
	}
	idx := buildScriptFileIndex(rep, facts)
	importers := map[string]map[string]bool{}
	for _, fact := range facts {
		if fact.IsTest {
			continue
		}
		recordFactImports(rep, fact, idx, importers)
	}
	for target, callers := range importers {
		rep.FileRefs[target] = len(callers)
	}
}

func recordFactImports(rep *model.Report, fact model.FileFact, idx scriptFileIndex, importers map[string]map[string]bool) {
	for _, imp := range fact.Imports {
		cleaned := path.Clean(strings.TrimSuffix(imp, "/"))
		target := resolveScriptTarget(cleaned, idx.byPath, idx.byStem, idx.byDirIndex)
		if target == "" || target == fact.Path {
			continue
		}
		addFileCodeEdge(rep, fact.Path, target)
		if importers[target] == nil {
			importers[target] = map[string]bool{}
		}
		importers[target][fact.Path] = true
	}
}

func resolveScriptTarget(imp string, byPath, byStem, byDirIndex map[string]string) string {
	if target, ok := byPath[imp]; ok {
		return target
	}
	if target, ok := byStem[imp]; ok {
		return target
	}
	if target, ok := byDirIndex[imp]; ok {
		return target
	}
	return ""
}

func addDirImportEdge(rep *model.Report, fromDir, toDir string) {
	if rep.DirImportEdges == nil {
		rep.DirImportEdges = map[string]map[string]bool{}
	}
	if rep.DirImportEdges[fromDir] == nil {
		rep.DirImportEdges[fromDir] = map[string]bool{}
	}
	rep.DirImportEdges[fromDir][toDir] = true
}

func addFileCodeEdge(rep *model.Report, fileA, fileB string) {
	if rep.FileCodeEdges == nil {
		rep.FileCodeEdges = map[string]map[string]bool{}
	}
	if rep.FileCodeEdges[fileA] == nil {
		rep.FileCodeEdges[fileA] = map[string]bool{}
	}
	if rep.FileCodeEdges[fileB] == nil {
		rep.FileCodeEdges[fileB] = map[string]bool{}
	}
	rep.FileCodeEdges[fileA][fileB] = true
	rep.FileCodeEdges[fileB][fileA] = true
}

func cleanDir(filePath string) string {
	return path.Dir(path.Clean(filePath))
}

func refDeltaDiffViolations(base, head model.Report, cfg config.Config) []model.Violation {
	emit := &qualityEmitter{cfg: cfg}
	emitRefDrops(base, head, cfg.Quality, emit)
	emitRefExplosions(base, head, cfg.Quality, emit)
	return emit.out
}

func emitRefDrops(base, head model.Report, quality config.Quality, emit *qualityEmitter) {
	minBase := quality.RefDropMinBase
	if minBase <= 0 || quality.RuleMode("ref-drop") == "off" {
		return
	}
	flaggedFiles := map[string]bool{}
	for _, key := range sortedTypeRefKeys(base.TypeRefs) {
		baseStat := base.TypeRefs[key]
		headStat, exists := head.TypeRefs[key]
		if !exists || baseStat.ProdRefs < minBase || headStat.ProdRefs > 1 {
			continue
		}
		flaggedFiles[headStat.File] = true
		emit.add("ref-drop", key, headStat.File, 0,
			fmt.Sprintf("%s prod refs dropped %d -> %d", key, baseStat.ProdRefs, headStat.ProdRefs),
			fmt.Sprintf("Verify %s callers were migrated cleanly or delete the orphaned type.", headStat.Name),
			baseStat.ProdRefs, headStat.ProdRefs)
	}
	for _, filePath := range sortedMapKeys(base.FileRefs) {
		baseRefs := base.FileRefs[filePath]
		headRefs, exists := head.FileRefs[filePath]
		if !exists || flaggedFiles[filePath] || baseRefs < minBase || headRefs > 1 {
			continue
		}
		emit.add("ref-drop", filePath, filePath, 0,
			fmt.Sprintf("%s inbound refs dropped %d -> %d", filePath, baseRefs, headRefs),
			fmt.Sprintf("Check whether %s was bypassed or orphaned by the refactor and remove dead code.", filePath),
			baseRefs, headRefs)
	}
}

func emitRefExplosions(base, head model.Report, quality config.Quality, emit *qualityEmitter) {
	minRefs := quality.RefExplosionMin
	if minRefs <= 0 || quality.RuleMode("ref-explosion") == "off" {
		return
	}
	flaggedFiles := map[string]bool{}
	for _, key := range sortedTypeRefKeys(head.TypeRefs) {
		if _, existed := base.TypeRefs[key]; existed {
			continue
		}
		headStat := head.TypeRefs[key]
		if headStat.ProdRefs < minRefs {
			continue
		}
		flaggedFiles[headStat.File] = true
		emit.add("ref-explosion", key, headStat.File, 0,
			fmt.Sprintf("new type %s already has %d prod refs (threshold %d)", key, headStat.ProdRefs, minRefs),
			fmt.Sprintf("Confirm new high-fan-in type %s belongs at the right layer boundary.", headStat.Name),
			0, headStat.ProdRefs)
	}
	for _, filePath := range sortedMapKeys(head.FileRefs) {
		if _, existed := base.FileRefs[filePath]; existed {
			continue
		}
		headRefs := head.FileRefs[filePath]
		if flaggedFiles[filePath] || headRefs < minRefs {
			continue
		}
		emit.add("ref-explosion", filePath, filePath, 0,
			fmt.Sprintf("new file %s already has %d inbound refs (threshold %d)", filePath, headRefs, minRefs),
			fmt.Sprintf("Confirm new hub file %s belongs at the right package boundary.", filePath),
			0, headRefs)
	}
}

func sortedTypeRefKeys(refs map[string]model.TypeRefStat) []string {
	keys := make([]string, 0, len(refs))
	for key := range refs {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
