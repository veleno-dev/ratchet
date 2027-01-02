package run

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/veleno-dev/ratchet/internal/analyze"
	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
	"github.com/veleno-dev/ratchet/internal/render"
	"github.com/veleno-dev/ratchet/internal/source"
)

type ScanOpts struct {
	Dir    string
	Ref    string
	Config string
}

type ScanResult struct {
	Label      string
	Config     config.Config
	Report     model.Report
	Violations []model.Violation
	Files      []model.SourceFile
}

func EvalScan(opts ScanOpts) (ScanResult, error) {
	dir := opts.Dir
	if dir == "" {
		dir = "."
	}
	cfg, err := config.Load(dir, opts.Config)
	if err != nil {
		return ScanResult{}, err
	}
	files, err := loadSourceFiles(dir, opts.Ref, cfg.Exclude)
	if err != nil {
		return ScanResult{}, err
	}
	rep := analyze.Analyze(files, cfg)
	viols := analyze.ScanViolations(rep, cfg)
	label := dir
	if opts.Ref != "" {
		label = dir + "@" + opts.Ref
	}
	return ScanResult{
		Label:      label,
		Config:     cfg,
		Report:     rep,
		Violations: viols,
		Files:      files,
	}, nil
}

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

func EvalWindow(opts WindowOpts) (analyze.WindowReport, bool, error) {
	cfg, err := config.Load(opts.Dir, opts.Config)
	if err != nil {
		return analyze.WindowReport{}, false, err
	}
	commits, since, sinceLabel, err := resolveWindow(opts.Commits, opts.Since, cfg)
	if err != nil {
		return analyze.WindowReport{}, false, err
	}
	if opts.Base != "" {
		wrep, err := evalWindowPR(opts, cfg, windowSpec{commits: commits, since: since, label: sinceLabel})
		return wrep, true, err
	}
	ref := opts.Ref
	if ref == "" {
		ref = "HEAD"
	}
	baseSHA, headSHA, count, err := source.WindowSpan(opts.Dir, ref, commits, since)
	if err != nil {
		return analyze.WindowReport{}, false, err
	}
	if count < 1 || baseSHA == "" || headSHA == "" {
		return analyze.WindowReport{}, false, nil
	}
	baseFiles, err := source.LoadGitRef(opts.Dir, baseSHA, cfg.Exclude)
	if err != nil {
		return analyze.WindowReport{}, false, err
	}
	headFiles, err := source.LoadGitRef(opts.Dir, headSHA, cfg.Exclude)
	if err != nil {
		return analyze.WindowReport{}, false, err
	}
	gitStats, err := source.WindowNumstat(opts.Dir, baseSHA, headSHA, cfg.Exclude)
	if err != nil {
		return analyze.WindowReport{}, false, err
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
		return analyze.WindowReport{}, false, err
	}
	wrep.Violations = append(wrep.Violations, histViols...)
	return wrep, true, nil
}

func Window(out io.Writer, opts WindowOpts) (int, error) {
	wrep, ok, err := EvalWindow(opts)
	if err != nil {
		return 2, err
	}
	if !ok {
		fmt.Fprintln(out, "PASS: fewer than 2 commits in history")
		return 0, nil
	}
	if err := render.Window(out, render.WindowInput{
		Format:     opts.Format,
		Report:     wrep,
		FailOnWarn: opts.FailOnWarn,
		SourceDir:  opts.Dir,
	}); err != nil {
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

func evalWindowPR(opts WindowOpts, cfg config.Config, spec windowSpec) (analyze.WindowReport, error) {
	winBaseSHA, baseRefSHA, count, err := source.WindowSpan(opts.Dir, opts.Base, spec.commits, spec.since)
	if err != nil {
		return analyze.WindowReport{}, err
	}
	if baseRefSHA == "" {
		return analyze.WindowReport{}, fmt.Errorf("window: base ref %q resolved to empty history", opts.Base)
	}
	singleCommitBase := count < 1 || winBaseSHA == ""
	if singleCommitBase {
		winBaseSHA = baseRefSHA
		count = 1
	}
	winBaseFiles, err := source.LoadGitRef(opts.Dir, winBaseSHA, cfg.Exclude)
	if err != nil {
		return analyze.WindowReport{}, err
	}
	baseRefFiles := winBaseFiles
	if !singleCommitBase {
		baseRefFiles, err = source.LoadGitRef(opts.Dir, baseRefSHA, cfg.Exclude)
		if err != nil {
			return analyze.WindowReport{}, err
		}
	}
	headFiles, err := loadSourceFiles(opts.Dir, opts.Head, cfg.Exclude)
	if err != nil {
		return analyze.WindowReport{}, err
	}
	headLabel := opts.Head
	if headLabel == "" {
		headLabel = "WORKTREE"
	}
	gitStats := source.WindowGitStats{FileGrowthCommits: map[string]int{}}
	if !singleCommitBase {
		gitStats, err = source.WindowNumstat(opts.Dir, winBaseSHA, baseRefSHA, cfg.Exclude)
		if err != nil {
			return analyze.WindowReport{}, err
		}
	}
	prAdded, prDeleted, grownFiles, err := source.DiffWorktreeNumstat(opts.Dir, opts.Base, opts.Head, cfg.Exclude)
	if err != nil {
		return analyze.WindowReport{}, err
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
		return analyze.WindowReport{}, err
	}
	wrep, _ := analyze.GateWindowPR(baseWin, headWin, prAdded, prDeleted)
	wrep.Violations, err = applyBless(wrep.Violations, opts.Dir, opts.Head, cfg)
	if err != nil {
		return analyze.WindowReport{}, err
	}
	return wrep, nil
}
