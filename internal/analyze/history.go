package analyze

import (
	"fmt"
	"sort"
	"strings"

	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
)

type FilePair struct {
	A string
	B string
}

type HistoryInput struct {
	Commits        int
	RecentCommits  int
	PriorCommits   int
	FileTouches    map[string]int
	RecentTouches  map[string]int
	PriorTouches   map[string]int
	PreRecentFiles map[string]bool
	CoChanges      map[FilePair]int
	ChangedFiles   map[string]bool
}

func HasHistoryRules(quality config.Quality) bool {
	return quality.RuleMode("churn-hotspot") != "off" ||
		quality.RuleMode("temp-spike") != "off" ||
		quality.RuleMode("temporal-coupling") != "off"
}

func EvaluateHistory(head model.Report, hist HistoryInput, cfg config.Config) []model.Violation {
	emit := &qualityEmitter{cfg: cfg}
	inScope := func(filePath string) bool {
		if hist.ChangedFiles == nil {
			return true
		}
		return hist.ChangedFiles[filePath]
	}

	evalChurnHotspots(head, hist, cfg, inScope, emit)
	evalTempSpikes(head, hist, cfg.Quality, inScope, emit)
	evalTemporalCoupling(head, hist, cfg.Quality, inScope, emit)
	return emit.out
}

func evalChurnHotspots(
	head model.Report,
	hist HistoryInput,
	cfg config.Config,
	inScope func(string) bool,
	emit *qualityEmitter,
) {
	minChurn := cfg.Quality.HotspotMinChurn
	minCognitive := cfg.Quality.HotspotMinCognitive
	if minChurn <= 0 || cfg.Quality.RuleMode("churn-hotspot") == "off" {
		return
	}
	maxCognitive := map[string]int{}
	for _, metric := range head.FuncMetrics {
		if metric.IsTest {
			continue
		}
		if metric.Cognitive > maxCognitive[metric.File] {
			maxCognitive[metric.File] = metric.Cognitive
		}
	}
	minNonGoLOC := max(300, cfg.Caps.FileLOC/2)
	for _, filePath := range sortedMapKeys(hist.FileTouches) {
		if !inScope(filePath) {
			continue
		}
		loc, exists := head.FileLOC[filePath]
		if !exists {
			continue
		}
		touches := hist.FileTouches[filePath]
		if touches < minChurn {
			continue
		}
		emitHotspot(hotspotCheck{
			filePath:     filePath,
			loc:          loc,
			touches:      touches,
			cognitive:    maxCognitive[filePath],
			minCognitive: minCognitive,
			minNonGoLOC:  minNonGoLOC,
		}, emit)
	}
}

type hotspotCheck struct {
	filePath     string
	loc          int
	touches      int
	cognitive    int
	minCognitive int
	minNonGoLOC  int
}

func emitHotspot(check hotspotCheck, emit *qualityEmitter) {
	if strings.HasSuffix(check.filePath, ".go") {
		if check.minCognitive > 0 && check.cognitive >= check.minCognitive {
			emit.add("churn-hotspot", check.filePath, check.filePath, 0,
				fmt.Sprintf("%s touched in %d commits with max cognitive complexity %d", check.filePath, check.touches, check.cognitive),
				fmt.Sprintf("Split or simplify the hottest functions in %s before adding more changes.", check.filePath),
				0, check.touches)
		}
		return
	}
	if check.loc >= check.minNonGoLOC {
		emit.add("churn-hotspot", check.filePath, check.filePath, 0,
			fmt.Sprintf("%s touched in %d commits with %d LOC", check.filePath, check.touches, check.loc),
			fmt.Sprintf("Split %s along responsibility seams to reduce churn concentration.", check.filePath),
			0, check.touches)
	}
}

func evalTempSpikes(
	head model.Report,
	hist HistoryInput,
	quality config.Quality,
	inScope func(string) bool,
	emit *qualityEmitter,
) {
	if quality.TempSpikeRecent <= 0 || quality.TempSpikeMinRecent <= 0 ||
		quality.RuleMode("temp-spike") == "off" ||
		hist.PriorCommits < quality.TempSpikeRecent {
		return
	}
	for _, filePath := range sortedMapKeys(hist.RecentTouches) {
		if !inScope(filePath) || !hist.PreRecentFiles[filePath] {
			continue
		}
		if _, exists := head.FileLOC[filePath]; !exists {
			continue
		}
		priorTouches := hist.PriorTouches[filePath]
		recentTouches := hist.RecentTouches[filePath]
		if priorTouches <= 1 && recentTouches >= quality.TempSpikeMinRecent {
			emit.add("temp-spike", filePath, filePath, 0,
				fmt.Sprintf("%s spiked %d -> %d commits in last %d commits", filePath, priorTouches, recentTouches, quality.TempSpikeRecent),
				fmt.Sprintf("%d commits touched this file within the last %d (uncommitted work counts as one more). If they belong to one feature, ignore. If unrelated changes keep landing here, name what they share.", recentTouches, quality.TempSpikeRecent),
				priorTouches, recentTouches)
		}
	}
}

func evalTemporalCoupling(
	head model.Report,
	hist HistoryInput,
	quality config.Quality,
	inScope func(string) bool,
	emit *qualityEmitter,
) {
	minCommits := quality.CouplingMinCommits
	minPct := quality.CouplingMinPct
	if minCommits <= 0 || quality.RuleMode("temporal-coupling") == "off" {
		return
	}
	ctx := couplingContext{
		head:       head,
		hist:       hist,
		minCommits: minCommits,
		minPct:     minPct,
		inScope:    inScope,
		emit:       emit,
	}
	for _, pair := range sortedFilePairs(hist.CoChanges) {
		evalCouplingPair(ctx, pair)
	}
}

type couplingContext struct {
	head       model.Report
	hist       HistoryInput
	minCommits int
	minPct     int
	inScope    func(string) bool
	emit       *qualityEmitter
}

func sortedFilePairs(coChanges map[FilePair]int) []FilePair {
	pairs := make([]FilePair, 0, len(coChanges))
	for pair := range coChanges {
		pairs = append(pairs, pair)
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].A != pairs[j].A {
			return pairs[i].A < pairs[j].A
		}
		return pairs[i].B < pairs[j].B
	})
	return pairs
}

func evalCouplingPair(ctx couplingContext, pair FilePair) {
	co := ctx.hist.CoChanges[pair]
	if co < ctx.minCommits || (!ctx.inScope(pair.A) && !ctx.inScope(pair.B)) {
		return
	}
	if _, existsA := ctx.head.FileLOC[pair.A]; !existsA {
		return
	}
	if _, existsB := ctx.head.FileLOC[pair.B]; !existsB {
		return
	}
	denom := ctx.hist.FileTouches[pair.A] + ctx.hist.FileTouches[pair.B] - co
	if denom <= 0 {
		return
	}
	pct := (co * 100) / denom
	if pct < ctx.minPct || filesHaveCodeOrImportEdge(ctx.head, pair.A, pair.B) {
		return
	}
	file := pair.A
	if !ctx.inScope(pair.A) && ctx.inScope(pair.B) {
		file = pair.B
	}
	target := pair.A + "<->" + pair.B
	ctx.emit.add("temporal-coupling", target, file, 0,
		fmt.Sprintf("%s and %s co-changed in %d commits (%d%% Jaccard) without a code/import edge", pair.A, pair.B, co, pct),
		fmt.Sprintf("Inspect hidden coupling between %s and %s; share a contract or colocate them.", pair.A, pair.B),
		co, pct)
}

func filesHaveCodeOrImportEdge(head model.Report, fileA, fileB string) bool {
	if head.FileCodeEdges[fileA][fileB] || head.FileCodeEdges[fileB][fileA] {
		return true
	}
	dirA := cleanDir(fileA)
	dirB := cleanDir(fileB)
	if strings.HasSuffix(fileA, ".go") && strings.HasSuffix(fileB, ".go") && dirA == dirB {
		return true
	}
	return head.DirImportEdges[dirA][dirB] || head.DirImportEdges[dirB][dirA]
}
