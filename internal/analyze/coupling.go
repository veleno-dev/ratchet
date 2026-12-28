package analyze

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/lang"
	"github.com/veleno-dev/ratchet/internal/model"
)

func pkgDirLabel(dir string) string {
	if dir == "" {
		return "."
	}
	return dir
}

func applyGoCoupling(rep *model.Report, goRes lang.GoResult, files []model.SourceFile, cfg config.Config) {
	if len(goRes.FileImportWeights) > 0 {
		rep.FileImportWeights = make(map[string]int, len(goRes.FileImportWeights))
		for filePath, weight := range goRes.FileImportWeights {
			rep.FileImportWeights[filePath] = weight
		}
	}
	clones := lang.DetectGoClones(goRes.CloneBlocks, cfg.Quality.CloneMinTokens)
	if len(clones) > 0 {
		rep.QualityFindings = append(rep.QualityFindings, clones...)
		sortQualityFindings(rep.QualityFindings)
	}
	rep.NearDuplicates = detectNearDuplicates(files, cfg)
	rep.PkgHubs = computePkgHubs(goRes, cfg.Quality.HubMinFanIn, cfg.Quality.HubMinFanOut)
	rep.PkgIslands = computePkgIslands(goRes, cfg.Quality.IslandMinFiles)
}

func sortQualityFindings(findings []model.QualityFinding) {
	sort.Slice(findings, func(i, j int) bool {
		a, b := findings[i], findings[j]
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

func computePkgHubs(goRes lang.GoResult, minFanIn, minFanOut int) []model.PkgHubMetric {
	if minFanIn <= 0 || minFanOut <= 0 {
		return nil
	}
	fanIn := map[string]int{}
	fanOut := map[string]int{}
	for pkgPath := range goRes.ProdPkgs {
		for imp := range goRes.ImportsGraph[pkgPath] {
			if imp == pkgPath {
				continue
			}
			if _, internal := goRes.ProdPkgs[imp]; !internal {
				continue
			}
			fanOut[pkgPath]++
			fanIn[imp]++
		}
	}
	var hubs []model.PkgHubMetric
	for pkgPath, relDir := range goRes.ProdPkgs {
		if fanIn[pkgPath] >= minFanIn && fanOut[pkgPath] >= minFanOut {
			hubs = append(hubs, model.PkgHubMetric{
				Pkg:    pkgPath,
				Dir:    relDir,
				FanIn:  fanIn[pkgPath],
				FanOut: fanOut[pkgPath],
			})
		}
	}
	sort.Slice(hubs, func(i, j int) bool {
		leftScore := hubs[i].FanIn + hubs[i].FanOut
		rightScore := hubs[j].FanIn + hubs[j].FanOut
		if leftScore != rightScore {
			return leftScore > rightScore
		}
		return hubs[i].Dir < hubs[j].Dir
	})
	return hubs
}

func computePkgIslands(goRes lang.GoResult, minFiles int) []model.PkgIslandMetric {
	if minFiles <= 0 {
		return nil
	}
	var results []model.PkgIslandMetric
	for pkgPath, relDir := range goRes.ProdPkgs {
		decls := goRes.PkgFileDecls[pkgPath]
		active := map[string]bool{}
		for filePath, count := range decls {
			if count >= 1 {
				active[filePath] = true
			}
		}
		if len(active) < minFiles {
			continue
		}
		islands := countUndirectedComponents(active, goRes.PkgFileGraph[pkgPath])
		if islands >= 2 {
			results = append(results, model.PkgIslandMetric{
				Pkg:     pkgPath,
				Dir:     relDir,
				Files:   len(active),
				Islands: islands,
			})
		}
	}
	sort.Slice(results, func(i, j int) bool {
		if results[i].Islands != results[j].Islands {
			return results[i].Islands > results[j].Islands
		}
		return results[i].Dir < results[j].Dir
	})
	return results
}

func countUndirectedComponents(nodes map[string]bool, edges map[string][]string) int {
	adj := buildUndirectedAdj(nodes, edges)
	visited := map[string]bool{}
	components := 0
	for node := range nodes {
		if visited[node] {
			continue
		}
		components++
		markComponent(node, adj, visited)
	}
	return components
}

func buildUndirectedAdj(nodes map[string]bool, edges map[string][]string) map[string][]string {
	adj := map[string][]string{}
	for from, targets := range edges {
		if !nodes[from] {
			continue
		}
		for _, to := range targets {
			if to != from && nodes[to] {
				adj[from] = append(adj[from], to)
				adj[to] = append(adj[to], from)
			}
		}
	}
	return adj
}

func markComponent(start string, adj map[string][]string, visited map[string]bool) {
	visited[start] = true
	queue := []string{start}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, next := range adj[cur] {
			if !visited[next] {
				visited[next] = true
				queue = append(queue, next)
			}
		}
	}
}

func couplingScanViolations(rep model.Report, cfg config.Config) []model.Violation {
	emit := &qualityEmitter{cfg: cfg}
	for _, nd := range rep.NearDuplicates {
		emit.add(nd.Rule, nd.Target, nd.File, nd.Line, nd.Message, nd.Fix, 0, 1)
	}
	for _, hub := range rep.PkgHubs {
		dir := pkgDirLabel(hub.Dir)
		emit.add("pkg-hub", dir, "", 0,
			fmt.Sprintf("%s is a coupling hub (fan-in %d, fan-out %d)", dir, hub.FanIn, hub.FanOut),
			fmt.Sprintf("Split %s or invert dependencies to reduce fan-in and fan-out.", dir),
			0, hub.FanIn+hub.FanOut)
	}
	for _, isl := range rep.PkgIslands {
		dir := pkgDirLabel(isl.Dir)
		emit.add("pkg-island", dir, "", 0,
			fmt.Sprintf("%s has %d disconnected file islands across %d files", dir, isl.Islands, isl.Files),
			fmt.Sprintf("Split disconnected file islands in %s into separate focused packages.", dir),
			0, isl.Islands)
	}
	if maxSyms := cfg.Quality.MaxFileImportSyms; maxSyms > 0 {
		for _, filePath := range sortedMapKeys(rep.FileImportWeights) {
			weight := rep.FileImportWeights[filePath]
			if weight > maxSyms {
				emit.add("file-import-weight", filePath, filePath, 0,
					fmt.Sprintf("%s uses %d distinct imported symbols (max %d)", filePath, weight, maxSyms),
					fmt.Sprintf("Split %s along dependency seams to use <= %d imported symbols.", filePath, maxSyms),
					0, weight)
			}
		}
	}
	return emit.out
}

func couplingDiffViolations(base, head model.Report, cfg config.Config) []model.Violation {
	emit := &qualityEmitter{cfg: cfg}
	diffNearDuplicates(base, head, emit)
	diffPkgHubs(base.PkgHubs, head.PkgHubs, emit)
	diffPkgIslands(base.PkgIslands, head.PkgIslands, emit)
	diffFileImportWeights(base.FileImportWeights, head.FileImportWeights, cfg.Quality.MaxFileImportSyms, emit)
	return emit.out
}

func isNewOrModified(filePath string, base, head model.Report) bool {
	baseLOC, existed := base.FileLOC[filePath]
	if !existed {
		return true
	}
	return head.FileLOC[filePath] != baseLOC
}

func diffNearDuplicates(base, head model.Report, emit *qualityEmitter) {
	basePairs := map[string]bool{}
	for _, nd := range base.NearDuplicates {
		basePairs[nd.Key] = true
	}
	for _, nd := range head.NearDuplicates {
		if basePairs[nd.Key] {
			continue
		}
		target := nd.Target
		file := nd.File
		msg := nd.Message
		if left, right, ok := strings.Cut(nd.Key, "<->"); ok &&
			isNewOrModified(left, base, head) && !isNewOrModified(right, base, head) {
			target, file = left, left
			msg = swapMessageFiles(msg, left, right)
		}
		emit.add(nd.Rule, target, file, nd.Line, msg, nd.Fix, 0, 1)
	}
}

func swapMessageFiles(msg, left, right string) string {
	msg = strings.Replace(msg, right, "\x00", 1)
	msg = strings.Replace(msg, left, right, 1)
	return strings.Replace(msg, "\x00", left, 1)
}

func reblameASTClones(viols []model.Violation, base, head model.Report, cfg config.Config) []model.Violation {
	out := make([]model.Violation, 0, len(viols))
	for _, v := range viols {
		if v.Rule == "ast-clone" {
			fileA, lineA, fileB, lineB, mid, ok := parseASTCloneMessage(v.Message)
			if ok && isNewOrModified(fileA, base, head) && !isNewOrModified(fileB, base, head) {
				if cfg.IsWaived("ast-clone", fileA) {
					continue
				}
				v.Target = fileA
				v.File = fileA
				v.Line = lineA
				v.Message = fmt.Sprintf("%s:%d:%s%s:%d", fileA, lineA, mid, fileB, lineB)
			}
		}
		out = append(out, v)
	}
	return out
}

func parseASTCloneMessage(msg string) (fileA string, lineA int, fileB string, lineB int, mid string, ok bool) {
	const sep = " matches "
	leftSide, rightSide, found := strings.Cut(msg, sep)
	if !found {
		return "", 0, "", 0, "", false
	}
	colonMid := strings.Index(leftSide, ": ")
	if colonMid < 0 {
		return "", 0, "", 0, "", false
	}
	fileB, lineB, ok = splitFileLine(leftSide[:colonMid])
	if !ok {
		return "", 0, "", 0, "", false
	}
	fileA, lineA, ok = splitFileLine(rightSide)
	if !ok {
		return "", 0, "", 0, "", false
	}
	return fileA, lineA, fileB, lineB, leftSide[colonMid:] + sep, true
}

func splitFileLine(spec string) (string, int, bool) {
	idx := strings.LastIndexByte(spec, ':')
	if idx <= 0 || idx+1 >= len(spec) {
		return "", 0, false
	}
	line, err := strconv.Atoi(spec[idx+1:])
	if err != nil {
		return "", 0, false
	}
	return spec[:idx], line, true
}

func diffPkgHubs(base, head []model.PkgHubMetric, emit *qualityEmitter) {
	baseHubs := map[string]model.PkgHubMetric{}
	for _, hub := range base {
		baseHubs[pkgDirLabel(hub.Dir)] = hub
	}
	for _, hub := range head {
		dir := pkgDirLabel(hub.Dir)
		headScore := hub.FanIn + hub.FanOut
		prev, existed := baseHubs[dir]
		prevScore := prev.FanIn + prev.FanOut
		if !existed {
			emit.add("pkg-hub", dir, "", 0,
				fmt.Sprintf("new coupling hub %s (fan-in %d, fan-out %d)", dir, hub.FanIn, hub.FanOut),
				fmt.Sprintf("Split %s or invert dependencies to reduce fan-in and fan-out.", dir),
				0, headScore)
		} else if headScore > prevScore {
			emit.add("pkg-hub", dir, "", 0,
				fmt.Sprintf("coupling hub %s grew %d -> %d (fan-in %d, fan-out %d)", dir, prevScore, headScore, hub.FanIn, hub.FanOut),
				fmt.Sprintf("Do not add new dependencies through %s; split or invert the edge.", dir),
				prevScore, headScore)
		}
	}
}

func diffPkgIslands(base, head []model.PkgIslandMetric, emit *qualityEmitter) {
	baseIslands := map[string]model.PkgIslandMetric{}
	for _, isl := range base {
		baseIslands[pkgDirLabel(isl.Dir)] = isl
	}
	for _, isl := range head {
		dir := pkgDirLabel(isl.Dir)
		prev, existed := baseIslands[dir]
		if !existed {
			emit.add("pkg-island", dir, "", 0,
				fmt.Sprintf("new pkg-island %s (%d islands across %d files)", dir, isl.Islands, isl.Files),
				fmt.Sprintf("Split disconnected file islands in %s into separate focused packages.", dir),
				0, isl.Islands)
		} else if isl.Islands > prev.Islands {
			emit.add("pkg-island", dir, "", 0,
				fmt.Sprintf("pkg-island %s grew %d -> %d islands across %d files", dir, prev.Islands, isl.Islands, isl.Files),
				fmt.Sprintf("Move newly disconnected files in %s into their own package.", dir),
				prev.Islands, isl.Islands)
		}
	}
}

func diffFileImportWeights(base, head map[string]int, maxSyms int, emit *qualityEmitter) {
	if maxSyms <= 0 {
		return
	}
	for _, filePath := range sortedMapKeys(head) {
		headSyms := head[filePath]
		if headSyms <= maxSyms {
			continue
		}
		baseSyms := base[filePath]
		if baseSyms <= maxSyms {
			emit.add("file-import-weight", filePath, filePath, 0,
				fmt.Sprintf("%s uses %d distinct imported symbols (max %d)", filePath, headSyms, maxSyms),
				fmt.Sprintf("Split %s along dependency seams to use <= %d imported symbols.", filePath, maxSyms),
				baseSyms, headSyms)
		} else if headSyms > baseSyms {
			emit.add("file-import-weight", filePath, filePath, 0,
				fmt.Sprintf("%s imported symbols grew %d -> %d (max %d)", filePath, baseSyms, headSyms, maxSyms),
				fmt.Sprintf("Do not widen dependencies in %s; extract new logic into a smaller file.", filePath),
				baseSyms, headSyms)
		}
	}
}

func sortedMapKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
