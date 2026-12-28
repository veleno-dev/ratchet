package run

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/veleno-dev/ratchet/internal/analyze"
	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
	"github.com/veleno-dev/ratchet/internal/render"
	"github.com/veleno-dev/ratchet/internal/source"
)

type WindowOpts struct {
	Dir        string
	Ref        string
	Base       string
	Head       string
	Commits    int
	Since      string
	Config     string
	Format     string
	FailOnWarn bool
}

type ReplayOpts struct {
	Dir     string
	Ref     string
	Step    int
	Limit   int
	Check   string
	Commits int
	Since   string
	Config  string
	Format  string
	MA      int
	Name    string
}

func resolveWindow(cliCommits int, cliSince string, cfg config.Config) (commits int, since time.Duration, sinceLabel string, err error) {
	cliSince = strings.TrimSpace(cliSince)
	if cliSince != "" {
		since, err = config.ParseDuration(cliSince)
		if err != nil {
			return 0, 0, "", err
		}
		sinceLabel = cliSince
		if cliCommits > 0 {
			commits = cliCommits
		}
		return commits, since, sinceLabel, nil
	}
	if cliCommits > 0 {
		return cliCommits, 0, "", nil
	}
	if cfgSince := strings.TrimSpace(cfg.Window.Since); cfgSince != "" {
		since, err = config.ParseDuration(cfgSince)
		if err != nil {
			return 0, 0, "", err
		}
		return 0, since, cfgSince, nil
	}
	commits = cfg.Window.Commits
	if commits <= 0 {
		commits = 15
	}
	return commits, 0, "", nil
}

func shortSHA(sha string) string {
	return sha[:min(7, len(sha))]
}

func Window(out io.Writer, opts WindowOpts) (int, error) {
	cfg, err := config.Load(opts.Dir, opts.Config)
	if err != nil {
		return 2, err
	}
	commits, since, sinceLabel, err := resolveWindow(opts.Commits, opts.Since, cfg)
	if err != nil {
		return 2, err
	}
	if opts.Base != "" {
		return windowPR(out, opts, cfg, windowSpec{commits: commits, since: since, label: sinceLabel})
	}
	baseSHA, headSHA, count, err := source.WindowSpan(opts.Dir, opts.Ref, commits, since)
	if err != nil {
		return 2, err
	}
	if count < 1 || baseSHA == "" || headSHA == "" {
		fmt.Fprintln(out, "PASS: fewer than 2 commits in history")
		return 0, nil
	}
	baseFiles, err := source.LoadGitRef(opts.Dir, baseSHA, cfg.Exclude)
	if err != nil {
		return 2, err
	}
	headFiles, err := source.LoadGitRef(opts.Dir, headSHA, cfg.Exclude)
	if err != nil {
		return 2, err
	}
	gitStats, err := source.WindowNumstat(opts.Dir, baseSHA, headSHA, cfg.Exclude)
	if err != nil {
		return 2, err
	}
	headRep := analyze.Analyze(headFiles, cfg)
	wrep := analyze.EvaluateWindow(
		analyze.Analyze(baseFiles, cfg),
		headRep,
		analyze.WindowStats{
			BaseSHA:           shortSHA(baseSHA),
			HeadSHA:           shortSHA(headSHA),
			Commits:           count,
			RequestedCommits:  commits,
			Since:             sinceLabel,
			Added:             gitStats.Added,
			Deleted:           gitStats.Deleted,
			FileGrowthCommits: gitStats.FileGrowthCommits,
		},
		cfg,
	)
	histViols, err := evaluateHistory(historyEvalOpts{dir: opts.Dir, ref: headSHA, headRep: headRep, cfg: cfg})
	if err != nil {
		return 2, err
	}
	wrep.Violations = append(wrep.Violations, histViols...)
	if err := render.Window(out, opts.Format, wrep, opts.FailOnWarn); err != nil {
		return 2, err
	}
	if model.ShouldFail(wrep.Violations, opts.FailOnWarn) {
		return 1, nil
	}
	return 0, nil
}

type windowSpec struct {
	commits int
	since   time.Duration
	label   string
}

func mergeGrowthCounts(base map[string]int, grown map[string]bool) map[string]int {
	merged := make(map[string]int, len(base)+len(grown))
	for filePath, growthCount := range base {
		merged[filePath] = growthCount
	}
	for filePath := range grown {
		merged[filePath]++
	}
	return merged
}

func windowPR(out io.Writer, opts WindowOpts, cfg config.Config, spec windowSpec) (int, error) {
	winBaseSHA, baseRefSHA, count, err := source.WindowSpan(opts.Dir, opts.Base, spec.commits, spec.since)
	if err != nil {
		return 2, err
	}
	if baseRefSHA == "" {
		return 2, fmt.Errorf("window: base ref %q resolved to empty history", opts.Base)
	}
	singleCommitBase := count < 1 || winBaseSHA == ""
	if singleCommitBase {
		winBaseSHA = baseRefSHA
		count = 1
	}
	winBaseFiles, err := source.LoadGitRef(opts.Dir, winBaseSHA, cfg.Exclude)
	if err != nil {
		return 2, err
	}
	baseRefFiles := winBaseFiles
	if !singleCommitBase {
		baseRefFiles, err = source.LoadGitRef(opts.Dir, baseRefSHA, cfg.Exclude)
		if err != nil {
			return 2, err
		}
	}
	headFiles, err := loadSourceFiles(opts.Dir, opts.Head, cfg.Exclude)
	if err != nil {
		return 2, err
	}
	headLabel := opts.Head
	if headLabel == "" {
		headLabel = "WORKTREE"
	}
	gitStats := source.WindowGitStats{FileGrowthCommits: map[string]int{}}
	if !singleCommitBase {
		gitStats, err = source.WindowNumstat(opts.Dir, winBaseSHA, baseRefSHA, cfg.Exclude)
		if err != nil {
			return 2, err
		}
	}
	prAdded, prDeleted, grownFiles, err := source.DiffWorktreeNumstat(opts.Dir, opts.Base, opts.Head, cfg.Exclude)
	if err != nil {
		return 2, err
	}
	headGrowth := mergeGrowthCounts(gitStats.FileGrowthCommits, grownFiles)
	winBaseRep := analyze.Analyze(winBaseFiles, cfg)
	baseRefRep := analyze.Analyze(baseRefFiles, cfg)
	headRep := analyze.Analyze(headFiles, cfg)
	baseWin := analyze.EvaluateWindow(winBaseRep, baseRefRep, analyze.WindowStats{
		BaseSHA:           shortSHA(winBaseSHA),
		HeadSHA:           shortSHA(baseRefSHA),
		Commits:           count,
		RequestedCommits:  spec.commits,
		Since:             spec.label,
		Added:             gitStats.Added,
		Deleted:           gitStats.Deleted,
		FileGrowthCommits: gitStats.FileGrowthCommits,
	}, cfg)
	headWin := analyze.EvaluateWindow(winBaseRep, headRep, analyze.WindowStats{
		BaseSHA:           shortSHA(winBaseSHA),
		HeadSHA:           headLabel,
		Commits:           count,
		RequestedCommits:  spec.commits,
		Since:             spec.label,
		Added:             gitStats.Added + prAdded,
		Deleted:           gitStats.Deleted + prDeleted,
		FileGrowthCommits: headGrowth,
	}, cfg)
	if err := attachWindowPRHistory(&baseWin, &headWin, windowPRHistoryOpts{
		dir:        opts.Dir,
		baseRef:    opts.Base,
		baseRefSHA: baseRefSHA,
		headRef:    opts.Head,
		baseRefRep: baseRefRep,
		headRep:    headRep,
		cfg:        cfg,
	}); err != nil {
		return 2, err
	}
	wrep, _ := analyze.GateWindowPR(baseWin, headWin, prAdded, prDeleted)
	wrep.Violations, err = applyBless(wrep.Violations, opts.Dir, opts.Head, cfg)
	if err != nil {
		return 2, err
	}
	if err := render.Window(out, opts.Format, wrep, opts.FailOnWarn); err != nil {
		return 2, err
	}
	if model.ShouldFail(wrep.Violations, opts.FailOnWarn) {
		return 1, nil
	}
	return 0, nil
}

func Replay(out io.Writer, opts ReplayOpts) (int, error) {
	if opts.Check != "" && opts.Check != "window" {
		return 2, fmt.Errorf("replay: unknown --check %q (expected window)", opts.Check)
	}
	step := opts.Step
	if step < 1 {
		step = 1
	}
	cfg, err := config.Load(opts.Dir, opts.Config)
	if err != nil {
		return 2, err
	}
	var winCommits int
	var winSince time.Duration
	var winSinceLabel string
	if opts.Check == "window" {
		winCommits, winSince, winSinceLabel, err = resolveWindow(opts.Commits, opts.Since, cfg)
		if err != nil {
			return 2, err
		}
	}
	// Limit <= 0 means full history.
	commits, err := source.CommitList(opts.Dir, opts.Ref, opts.Limit)
	if err != nil {
		return 2, err
	}

	var cache map[string]model.Report
	if opts.Check != "" {
		cache = map[string]model.Report{}
	}
	analyzeSHA := func(sha string) (model.Report, error) {
		if cache != nil {
			if rep, ok := cache[sha]; ok {
				return rep, nil
			}
		}
		files, err := source.LoadGitRef(opts.Dir, sha, cfg.Exclude)
		if err != nil {
			return model.Report{}, err
		}
		rep := analyze.Analyze(files, cfg)
		if cache != nil {
			cache[sha] = rep
		}
		return rep, nil
	}

	repoName := strings.TrimSpace(opts.Name)
	if repoName == "" {
		if abs, err := filepath.Abs(opts.Dir); err == nil {
			repoName = filepath.Base(abs)
		} else {
			repoName = filepath.Base(opts.Dir)
		}
	}
	res := render.ReplayResult{
		Repo:  repoName,
		Ref:   opts.Ref,
		Check: opts.Check,
	}
	if opts.Check == "window" {
		res.WindowRuleCounts = map[string]int{}
	}
	prevSHA := ""
	for i, c := range commits {
		if i != 0 && i != len(commits)-1 && i%step != 0 {
			continue
		}
		rep, err := analyzeSHA(c.SHA)
		if err != nil {
			return 2, err
		}
		_, maxCmd := rep.MaxCmdBin()
		pt := render.ReplayPoint{
			Index: i + 1, Date: c.Date, Unix: c.Unix, SHA: shortSHA(c.SHA),
			ProdLOC: rep.ProdLOC, Dirs: len(rep.AllDirs), MaxCmdLOC: maxCmd,
			BigFiles: len(rep.BigFiles), GodTypes: len(rep.GodTypes),
			TestOnly: len(rep.TestOnlyTypes), Parallels: len(rep.Parallels), Unwired: len(rep.UnwiredPkgs),
		}
		for _, fr := range cfg.Freeze {
			pt.FrozenLOC += rep.PrefixLOC(fr.Path)
		}
		if prevSHA != "" {
			if a, d, err := source.DiffNumstat(opts.Dir, prevSHA, c.SHA, cfg.Exclude); err == nil {
				pt.Added, pt.Deleted = a, d
				if a > 0 {
					pt.DelPct = (d * 100) / a
				}
				res.TotalAdded += a
				res.TotalDeleted += d
			}
		}
		if opts.Check == "window" {
			baseIdx, count := source.WindowBaseIndex(commits, i, winCommits, winSince)
			if count < 1 {
				pt.Status = "SKIP"
			} else {
				baseSHA, headSHA := commits[baseIdx].SHA, c.SHA
				baseRep, err := analyzeSHA(baseSHA)
				if err != nil {
					return 2, err
				}
				gitStats, err := source.WindowNumstat(opts.Dir, baseSHA, headSHA, cfg.Exclude)
				if err != nil {
					return 2, err
				}
				wrep := analyze.EvaluateWindow(baseRep, rep, analyze.WindowStats{
					BaseSHA:           shortSHA(baseSHA),
					HeadSHA:           shortSHA(headSHA),
					Commits:           count,
					RequestedCommits:  winCommits,
					Since:             winSinceLabel,
					Added:             gitStats.Added,
					Deleted:           gitStats.Deleted,
					FileGrowthCommits: gitStats.FileGrowthCommits,
				}, cfg)
				pt.BaseSHA = shortSHA(baseSHA)
				pt.WinCommits = count
				if !model.ShouldFail(wrep.Violations, false) {
					pt.Status = "PASS"
				} else {
					pt.Status = "ALERT"
					pt.AlertRules = map[string]int{}
					for _, v := range wrep.Violations {
						pt.AlertRules[v.Rule]++
						res.WindowRuleCounts[v.Rule]++
					}
					res.AlertCheckpoints++
					if res.FirstAlert == nil {
						rulesCopy := make(map[string]int, len(pt.AlertRules))
						for k, v := range pt.AlertRules {
							rulesCopy[k] = v
						}
						res.FirstAlert = &render.ReplayFirstAlert{
							Index: pt.Index,
							Date:  pt.Date,
							SHA:   pt.SHA,
							Rules: rulesCopy,
						}
					}
				}
			}
		}
		prevSHA = c.SHA
		res.Points = append(res.Points, pt)
	}
	if res.TotalAdded > 0 {
		res.TotalDelPct = (res.TotalDeleted * 100) / res.TotalAdded
	}
	if res.TotalAdded >= 10000 && res.TotalDelPct < 10 {
		res.BloatAlert = true
		res.AlertReason = fmt.Sprintf("sustained additive bloat: +%d / -%d prod LOC (%d%% deletion < 10%%)",
			res.TotalAdded, res.TotalDeleted, res.TotalDelPct)
	}
	render.ComputeReplayTrends(&res, opts.MA)
	if err := render.Replay(out, opts.Format, res); err != nil {
		return 2, err
	}
	return 0, nil
}
