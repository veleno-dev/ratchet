package analyze

import (
	"fmt"
	"sort"

	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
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

	baseDirs := map[string]bool{}
	for _, d := range baseRep.AllDirs {
		baseDirs[d] = true
	}
	headDirs := map[string]bool{}
	for _, d := range headRep.AllDirs {
		headDirs[d] = true
	}
	var newDirs, deletedDirs []string
	for _, d := range headRep.AllDirs {
		if !baseDirs[d] {
			newDirs = append(newDirs, d)
		}
	}
	for _, d := range baseRep.AllDirs {
		if !headDirs[d] {
			deletedDirs = append(deletedDirs, d)
		}
	}
	sort.Strings(newDirs)
	sort.Strings(deletedDirs)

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

	add := func(rule, target, file, msg, fix string, bVal, hVal int) {
		if cfg.IsWaived(rule, target) {
			return
		}
		rep.Violations = append(rep.Violations, model.Violation{
			Rule: rule, Target: target, File: file, Message: msg, Fix: fix, Base: bVal, Head: hVal,
		})
	}

	// 1. Cumulative additive bloat budget
	if w.MaxAdded > 0 && stats.Added >= w.MaxAdded && delPct < w.MinDelPct {
		add("window-bloat-budget", "window", "",
			fmt.Sprintf("last %d merges added +%d / -%d prod LOC (%d%% deletion < %d%%)",
				stats.Commits, stats.Added, stats.Deleted, delPct, w.MinDelPct),
			"Schedule a teardown/consolidation pass with net negative LOC or freeze superseded legacy paths in ratchet.yaml.",
			stats.Deleted, stats.Added)
	}

	// 2. Cumulative over-cap file creep & repeated churn across PRs
	for _, bf := range headRep.BigFiles {
		bLOC := baseRep.FileLOC[bf.Path]
		delta := bf.LOC - bLOC
		commits := stats.FileGrowthCommits[bf.Path]
		if delta <= 0 {
			continue
		}
		crossedCap := bLOC <= cfg.Caps.FileLOC
		overGrowth := w.FileGrowth > 0 && delta > w.FileGrowth
		overChurn := w.ChurnCommits > 0 && commits >= w.ChurnCommits && delta >= 30
		if crossedCap || overGrowth || overChurn {
			rep.ChurnFiles = append(rep.ChurnFiles, ChurnFile{
				Path: bf.Path, BaseLOC: bLOC, HeadLOC: bf.LOC, Delta: delta, Commits: commits,
			})
			add("window-file-creep", bf.Path, bf.Path,
				fmt.Sprintf("%s crept %d -> %d LOC (+%d across %d commits in last %d merges)",
					bf.Path, bLOC, bf.LOC, delta, commits, stats.Commits),
				fmt.Sprintf("Extract a cohesive module out of %s so small PRs stop piling onto it.", bf.Path),
				bLOC, bf.LOC)
		}
	}

	// 3. Cumulative cmd/* binary creep
	var headBins []string
	for bin := range headRep.CmdBins {
		headBins = append(headBins, bin)
	}
	sort.Strings(headBins)
	for _, bin := range headBins {
		hLOC := headRep.CmdBins[bin]
		bLOC := baseRep.CmdBins[bin]
		if hLOC > cfg.Caps.CmdLOC && (bLOC <= cfg.Caps.CmdLOC || (w.CmdGrowth > 0 && hLOC-bLOC > w.CmdGrowth)) {
			add("window-cmd-creep", bin, "",
				fmt.Sprintf("%s crept %d -> %d LOC (+%d across last %d merges)",
					bin, bLOC, hLOC, hLOC-bLOC, stats.Commits),
				fmt.Sprintf("Extract domain logic from %s into internal/ packages.", bin),
				bLOC, hLOC)
		}
	}

	// 4. Cumulative frozen legacy path creep
	for _, fr := range cfg.Freeze {
		bLOC := baseRep.PrefixLOC(fr.Path)
		hLOC := headRep.PrefixLOC(fr.Path)
		if w.FreezeGrowth > 0 && hLOC-bLOC > w.FreezeGrowth {
			msg := fmt.Sprintf("frozen %s crept %d -> %d LOC (+%d across last %d merges)",
				fr.Path, bLOC, hLOC, hLOC-bLOC, stats.Commits)
			if fr.Reason != "" {
				msg += " (" + fr.Reason + ")"
			}
			add("window-freeze-creep", fr.Path, "", msg,
				fmt.Sprintf("Stop landing incremental additions in %s; finish migrating callers and delete legacy code.", fr.Path),
				bLOC, hLOC)
		}
	}

	// 5. Pure additive directory / package fan-out
	if w.MaxNewDirs > 0 && len(newDirs) >= w.MaxNewDirs && len(deletedDirs) == 0 {
		add("window-dir-fanout", "dirs", "",
			fmt.Sprintf("added %d new prod dirs with 0 deleted across last %d merges",
				len(newDirs), stats.Commits),
			"Review new directories for parallel/superseded paths, consolidate duplicates, or freeze legacy paths.",
			0, len(newDirs))
	}

	// 6. Structural regressions across the window (reuse Diff rules so waivers apply)
	winCfg := cfg
	winCfg.Slack.GodMethods = cfg.Window.GodMethods
	for _, v := range Diff(baseRep, headRep, winCfg) {
		switch v.Rule {
		case "god-type", "test-only-prod", "parallel-impl", "unwired-pkg", "forbid-import", "protect-file", "protect-files", "protect-loc",
			"forbidden-suffix", "test-name", "telescoping-wrapper", "file-hygiene", "code-golf", "func-complexity", "func-params", "func-tail",
			"ast-clone", "near-duplicate", "pkg-hub", "pkg-island", "file-import-weight", "ref-drop", "ref-explosion":
			rep.Violations = append(rep.Violations, v)
		}
	}

	return rep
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
