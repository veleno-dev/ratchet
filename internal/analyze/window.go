package analyze

import (
	"fmt"
	"sort"

	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
	"github.com/veleno-dev/ratchet/internal/rules"
)

type WindowStats struct {
	BaseSHA           string
	HeadSHA           string
	Commits           int
	RequestedCommits  int
	Since             string
	Added             int
	Deleted           int
	FileGrowthCommits map[string]int
}

type ChurnFile struct {
	Path    string `json:"path"`
	BaseLOC int    `json:"base_loc"`
	HeadLOC int    `json:"head_loc"`
	Delta   int    `json:"delta"`
	Commits int    `json:"commits"`
}

type WindowReport struct {
	BaseSHA          string            `json:"base_sha"`
	HeadSHA          string            `json:"head_sha"`
	Commits          int               `json:"commits"`
	RequestedCommits int               `json:"requested_commits,omitempty"`
	Since            string            `json:"since,omitempty"`
	Added            int               `json:"added"`
	Deleted          int               `json:"deleted"`
	DelPct           int               `json:"del_pct"`
	ProdLOCBase      int               `json:"prod_loc_base"`
	ProdLOCHead      int               `json:"prod_loc_head"`
	NewDirs          []string          `json:"new_dirs"`
	DeletedDirs      []string          `json:"deleted_dirs"`
	ChurnFiles       []ChurnFile       `json:"churn_files"`
	Violations       []model.Violation `json:"violations"`
	PRNote           string            `json:"pr_note,omitempty"`
}

func EvaluateWindow(baseRep, headRep model.Report, stats WindowStats, cfg config.Config) WindowReport {
	w := cfg.Window
	delPct := 0
	if stats.Added > 0 {
		delPct = (stats.Deleted * 100) / stats.Added
	}
	newDirs, deletedDirs := diffDirs(baseRep.AllDirs, headRep.AllDirs)

	rep := WindowReport{
		BaseSHA:          stats.BaseSHA,
		HeadSHA:          stats.HeadSHA,
		Commits:          stats.Commits,
		RequestedCommits: stats.RequestedCommits,
		Since:            stats.Since,
		Added:            stats.Added,
		Deleted:          stats.Deleted,
		DelPct:           delPct,
		ProdLOCBase:      baseRep.ProdLOC,
		ProdLOCHead:      headRep.ProdLOC,
		NewDirs:          newDirs,
		DeletedDirs:      deletedDirs,
	}

	if w.MaxAdded > 0 && stats.Added >= w.MaxAdded && delPct < w.MinDelPct {
		appendWindowViolation(&rep, cfg, model.Violation{
			Rule:    "window-bloat-budget",
			Target:  "window",
			Message: fmt.Sprintf("last %d merges added +%d / -%d prod LOC (%d%% deletion < %d%%)", stats.Commits, stats.Added, stats.Deleted, delPct, w.MinDelPct),
			Fix:     "Schedule a teardown/consolidation pass with net negative LOC or freeze superseded legacy paths in ratchet.yaml.",
			Base:    stats.Deleted,
			Head:    stats.Added,
		})
	}

	evaluateWindowFileCreep(&rep, baseRep, headRep, stats, cfg)
	evaluateWindowCmdCreep(&rep, baseRep, headRep, stats, cfg)
	evaluateWindowFreezeCreep(&rep, baseRep, headRep, stats, cfg)

	if w.MaxNewDirs > 0 && len(newDirs) >= w.MaxNewDirs && len(deletedDirs) == 0 {
		appendWindowViolation(&rep, cfg, model.Violation{
			Rule:    "window-dir-fanout",
			Target:  "dirs",
			Message: fmt.Sprintf("added %d new prod dirs with 0 deleted across last %d merges", len(newDirs), stats.Commits),
			Fix:     "Review new directories for parallel/superseded paths, consolidate duplicates, or freeze legacy paths.",
			Head:    len(newDirs),
		})
	}

	winCfg := cfg
	winCfg.Slack.GodMethods = cfg.Window.GodMethods
	for _, v := range Diff(baseRep, headRep, winCfg) {
		if isWindowRegressionRule(v.Rule) {
			rep.Violations = append(rep.Violations, v)
		}
	}

	return rep
}

func appendWindowViolation(rep *WindowReport, cfg config.Config, v model.Violation) {
	if cfg.IsWaived(v.Rule, v.Target) {
		return
	}
	rep.Violations = append(rep.Violations, v)
}

func diffDirs(baseAll, headAll []string) ([]string, []string) {
	baseDirs := make(map[string]bool, len(baseAll))
	for _, d := range baseAll {
		baseDirs[d] = true
	}
	headDirs := make(map[string]bool, len(headAll))
	for _, d := range headAll {
		headDirs[d] = true
	}
	var newDirs, deletedDirs []string
	for _, d := range headAll {
		if !baseDirs[d] {
			newDirs = append(newDirs, d)
		}
	}
	for _, d := range baseAll {
		if !headDirs[d] {
			deletedDirs = append(deletedDirs, d)
		}
	}
	sort.Strings(newDirs)
	sort.Strings(deletedDirs)
	return newDirs, deletedDirs
}

func evaluateWindowFileCreep(rep *WindowReport, baseRep, headRep model.Report, stats WindowStats, cfg config.Config) {
	w := cfg.Window
	for _, bf := range headRep.BigFiles {
		bLOC := baseRep.FileLOC[bf.Path]
		delta := bf.LOC - bLOC
		if delta <= 0 {
			continue
		}
		commits := stats.FileGrowthCommits[bf.Path]
		crossedCap := bLOC <= cfg.Caps.FileLOCFor(bf.Path)
		overGrowth := w.FileGrowth > 0 && delta > w.FileGrowth
		overChurn := w.ChurnCommits > 0 && commits >= w.ChurnCommits && delta >= 30
		if !crossedCap && !overGrowth && !overChurn {
			continue
		}
		rep.ChurnFiles = append(rep.ChurnFiles, ChurnFile{
			Path: bf.Path, BaseLOC: bLOC, HeadLOC: bf.LOC, Delta: delta, Commits: commits,
		})
		appendWindowViolation(rep, cfg, model.Violation{
			Rule:    "window-file-creep",
			Target:  bf.Path,
			File:    bf.Path,
			Message: fmt.Sprintf("%s crept %d -> %d LOC (+%d across %d commits in last %d merges)", bf.Path, bLOC, bf.LOC, delta, commits, stats.Commits),
			Fix:     fmt.Sprintf("Extract a cohesive module out of %s so small PRs stop piling onto it.", bf.Path),
			Base:    bLOC,
			Head:    bf.LOC,
		})
	}
}

func evaluateWindowCmdCreep(rep *WindowReport, baseRep, headRep model.Report, stats WindowStats, cfg config.Config) {
	w := cfg.Window
	headBins := make([]string, 0, len(headRep.CmdBins))
	for bin := range headRep.CmdBins {
		headBins = append(headBins, bin)
	}
	sort.Strings(headBins)
	for _, bin := range headBins {
		hLOC := headRep.CmdBins[bin]
		bLOC := baseRep.CmdBins[bin]
		if hLOC <= cfg.Caps.CmdLOC {
			continue
		}
		if bLOC > cfg.Caps.CmdLOC && (w.CmdGrowth <= 0 || hLOC-bLOC <= w.CmdGrowth) {
			continue
		}
		appendWindowViolation(rep, cfg, model.Violation{
			Rule:    "window-cmd-creep",
			Target:  bin,
			Message: fmt.Sprintf("%s crept %d -> %d LOC (+%d across last %d merges)", bin, bLOC, hLOC, hLOC-bLOC, stats.Commits),
			Fix:     fmt.Sprintf("Extract domain logic from %s into internal/ packages.", bin),
			Base:    bLOC,
			Head:    hLOC,
		})
	}
}

func evaluateWindowFreezeCreep(rep *WindowReport, baseRep, headRep model.Report, stats WindowStats, cfg config.Config) {
	w := cfg.Window
	if w.FreezeGrowth <= 0 {
		return
	}
	for _, fr := range cfg.Freeze {
		bLOC := baseRep.PrefixLOC(fr.Path)
		hLOC := headRep.PrefixLOC(fr.Path)
		if hLOC-bLOC <= w.FreezeGrowth {
			continue
		}
		msg := fmt.Sprintf("frozen %s crept %d -> %d LOC (+%d across last %d merges)", fr.Path, bLOC, hLOC, hLOC-bLOC, stats.Commits)
		if fr.Reason != "" {
			msg += " (" + fr.Reason + ")"
		}
		appendWindowViolation(rep, cfg, model.Violation{
			Rule:    "window-freeze-creep",
			Target:  fr.Path,
			Message: msg,
			Fix:     fmt.Sprintf("Stop landing incremental additions in %s; finish migrating callers and delete legacy code.", fr.Path),
			Base:    bLOC,
			Head:    hLOC,
		})
	}
}

func isWindowRegressionRule(rule string) bool {
	switch rule {
	case "god-type", "test-only-prod", "parallel-impl", "unwired-pkg", "forbid-import",
		"protect-file", "protect-files", "protect-loc":
		return true
	}
	_, ok := rules.Load().Lookup(rule)
	return ok
}

type violationKey struct {
	rule   string
	target string
}

func errorViolationsByKey(viols []model.Violation) map[violationKey]model.Violation {
	out := map[violationKey]model.Violation{}
	for _, v := range viols {
		if !v.IsWarning() {
			out[violationKey{rule: v.Rule, target: v.Target}] = v
		}
	}
	return out
}

func warningsOnly(viols []model.Violation) []model.Violation {
	var out []model.Violation
	for _, v := range viols {
		if v.IsWarning() {
			out = append(out, v)
		}
	}
	return out
}

func errorWorsened(baseWin, headWin WindowReport, baseErrors, headErrors map[violationKey]model.Violation) bool {
	baseNet := baseWin.Added - baseWin.Deleted
	headNet := headWin.Added - headWin.Deleted
	for key, headViolation := range headErrors {
		baseViolation, exists := baseErrors[key]
		if !exists {
			return true
		}
		if key.rule == "window-bloat-budget" {
			if headWin.DelPct < baseWin.DelPct || headNet > baseNet {
				return true
			}
			continue
		}
		if key.rule == "ref-drop" {
			if headViolation.Head < baseViolation.Head {
				return true
			}
			continue
		}
		if headViolation.Head > baseViolation.Head {
			return true
		}
	}
	return false
}

func errorImproved(baseWin, headWin WindowReport, baseErrors, headErrors map[violationKey]model.Violation) bool {
	baseNet := baseWin.Added - baseWin.Deleted
	headNet := headWin.Added - headWin.Deleted
	for key, baseViolation := range baseErrors {
		headViolation, exists := headErrors[key]
		if !exists {
			return true
		}
		if key.rule == "window-bloat-budget" {
			if headWin.DelPct > baseWin.DelPct && headNet < baseNet {
				return true
			}
			continue
		}
		if key.rule == "ref-drop" {
			if headViolation.Head > baseViolation.Head {
				return true
			}
			continue
		}
		if headViolation.Head < baseViolation.Head {
			return true
		}
	}
	return false
}

// GateWindowPR evaluates a PR window report against the trunk base window so cleanup and non-prod PRs never deadlock on a red trunk.
func GateWindowPR(baseWin, headWin WindowReport, prAdded, prDeleted int) (WindowReport, bool) {
	headErrors := errorViolationsByKey(headWin.Violations)
	if len(headErrors) == 0 {
		return headWin, true
	}
	baseErrors := errorViolationsByKey(baseWin.Violations)
	if len(baseErrors) == 0 {
		return headWin, false
	}
	if errorWorsened(baseWin, headWin, baseErrors, headErrors) {
		return headWin, false
	}
	if prAdded == 0 && prDeleted == 0 {
		headWin.Violations = warningsOnly(headWin.Violations)
		headWin.PRNote = "base window red, PR changes no prod code"
		return headWin, true
	}
	if prDeleted > prAdded || errorImproved(baseWin, headWin, baseErrors, headErrors) {
		headWin.Violations = warningsOnly(headWin.Violations)
		headWin.PRNote = "base window red, PR strictly improved breached target / net-negative prod LOC"
		return headWin, true
	}
	return headWin, false
}
