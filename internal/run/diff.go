package run

import (
	"fmt"
	"io"
	"strings"

	"github.com/veleno-dev/ratchet/internal/analyze"
	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
	"github.com/veleno-dev/ratchet/internal/render"
	"github.com/veleno-dev/ratchet/internal/source"
)

type DiffOpts struct {
	Dir        string
	Base       string
	Head       string
	FreezeCSV  string
	Config     string
	Format     string
	FailOnWarn bool
}

func loadSourceFiles(dir, ref string, excludes []string) ([]model.SourceFile, error) {
	if ref != "" {
		return source.LoadGitRef(dir, ref, excludes)
	}
	return source.LoadDir(dir, excludes)
}

func toHistoryInput(stats source.HistoryStats, changed map[string]bool) analyze.HistoryInput {
	coChanges := make(map[analyze.FilePair]int, len(stats.CoChanges))
	for pair, count := range stats.CoChanges {
		coChanges[analyze.FilePair{A: pair.A, B: pair.B}] = count
	}
	return analyze.HistoryInput{
		Commits:        stats.Commits,
		RecentCommits:  stats.RecentCommits,
		PriorCommits:   stats.PriorCommits,
		FileTouches:    stats.FileTouches,
		RecentTouches:  stats.RecentTouches,
		PriorTouches:   stats.PriorTouches,
		PreRecentFiles: stats.PreRecentFiles,
		CoChanges:      coChanges,
		ChangedFiles:   changed,
	}
}

type historyEvalOpts struct {
	dir          string
	ref          string
	headRep      model.Report
	changed      map[string]bool
	virtualFiles map[string]bool
	cfg          config.Config
}

func evaluateHistory(opts historyEvalOpts) ([]model.Violation, error) {
	if !analyze.HasHistoryRules(opts.cfg.Quality) {
		return nil, nil
	}
	stats, err := source.LoadHistory(source.HistoryOpts{
		Repo:           opts.dir,
		Ref:            opts.ref,
		MaxCommits:     opts.cfg.Quality.HistoryCommits,
		RecentN:        opts.cfg.Quality.TempSpikeRecent,
		MaxCommitFiles: opts.cfg.Quality.CouplingMaxCommitFiles,
		Exclude:        opts.cfg.Exclude,
	})
	if err != nil {
		return nil, fmt.Errorf("load history: %w", err)
	}
	if len(opts.virtualFiles) > 0 {
		source.AddVirtualCommit(&stats, opts.virtualFiles, opts.cfg.Quality.CouplingMaxCommitFiles)
	}
	return analyze.EvaluateHistory(opts.headRep, toHistoryInput(stats, opts.changed), opts.cfg), nil
}

type prHistoryOpts struct {
	dir     string
	baseRef string
	headRef string
	headRep model.Report
	cfg     config.Config
}

func evaluatePRHeadHistory(opts prHistoryOpts, changed map[string]bool) ([]model.Violation, error) {
	histRef := opts.headRef
	var virtualFiles map[string]bool
	if histRef == "" {
		histRef = "HEAD"
		var err error
		virtualFiles, err = source.ChangedProdFiles(opts.dir, "HEAD", "", opts.cfg.Exclude)
		if err != nil {
			return nil, fmt.Errorf("uncommitted files: %w", err)
		}
	}
	return evaluateHistory(historyEvalOpts{
		dir:          opts.dir,
		ref:          histRef,
		headRep:      opts.headRep,
		changed:      changed,
		virtualFiles: virtualFiles,
		cfg:          opts.cfg,
	})
}

type windowPRHistoryOpts struct {
	dir        string
	baseRef    string
	baseRefSHA string
	headRef    string
	baseRefRep model.Report
	headRep    model.Report
	cfg        config.Config
}

func attachWindowPRHistory(baseWin, headWin *analyze.WindowReport, opts windowPRHistoryOpts) error {
	if !analyze.HasHistoryRules(opts.cfg.Quality) {
		return nil
	}
	prChanged, err := source.ChangedProdFiles(opts.dir, opts.baseRef, opts.headRef, opts.cfg.Exclude)
	if err != nil {
		return fmt.Errorf("changed files: %w", err)
	}
	baseHist, err := evaluateHistory(historyEvalOpts{
		dir:     opts.dir,
		ref:     opts.baseRefSHA,
		headRep: opts.baseRefRep,
		changed: prChanged,
		cfg:     opts.cfg,
	})
	if err != nil {
		return err
	}
	headHist, err := evaluatePRHeadHistory(prHistoryOpts{
		dir:     opts.dir,
		baseRef: opts.baseRef,
		headRef: opts.headRef,
		headRep: opts.headRep,
		cfg:     opts.cfg,
	}, prChanged)
	if err != nil {
		return err
	}
	baseWin.Violations = append(baseWin.Violations, baseHist...)
	headWin.Violations = append(headWin.Violations, headHist...)
	return nil
}

func appendPRHistory(viols []model.Violation, opts prHistoryOpts) ([]model.Violation, error) {
	if !analyze.HasHistoryRules(opts.cfg.Quality) {
		return viols, nil
	}
	changed, err := source.ChangedProdFiles(opts.dir, opts.baseRef, opts.headRef, opts.cfg.Exclude)
	if err != nil {
		return nil, fmt.Errorf("changed files: %w", err)
	}
	histViols, err := evaluatePRHeadHistory(opts, changed)
	if err != nil {
		return nil, err
	}
	return append(viols, histViols...), nil
}

func matchAnyAppendOnly(filePath string, rules []config.AppendOnlyRule) bool {
	for _, rule := range rules {
		if rule.Mode != "off" && analyze.MatchContractPath(rule.Path, filePath) {
			return true
		}
	}
	return false
}

func evaluateContractsAndDigest(opts DiffOpts, cfg config.Config) ([]model.Violation, error) {
	changed, err := source.ChangedFilesAll(opts.Dir, opts.Base, opts.Head, cfg.Exclude)
	if err != nil {
		return nil, fmt.Errorf("changed contract files: %w", err)
	}
	appendFiles := map[string]analyze.AppendFilePair{}
	for _, filePath := range changed {
		if !matchAnyAppendOnly(filePath, cfg.AppendOnly) {
			continue
		}
		baseBytes, inBase, err := source.ReadFileAtRef(opts.Dir, opts.Base, filePath)
		if err != nil {
			return nil, fmt.Errorf("read base %s: %w", filePath, err)
		}
		headBytes, inHead, err := source.ReadFileAtRef(opts.Dir, opts.Head, filePath)
		if err != nil {
			return nil, fmt.Errorf("read head %s: %w", filePath, err)
		}
		appendFiles[filePath] = analyze.AppendFilePair{
			Base:          baseBytes,
			Head:          headBytes,
			ExistedInBase: inBase,
			ExistsInHead:  inHead,
		}
	}
	viols := analyze.EvaluateContracts(analyze.ContractDiffInput{
		ChangedFiles: changed,
		AppendFiles:  appendFiles,
	}, cfg)
	if agentsData, ok, err := source.ReadFileAtRef(opts.Dir, opts.Head, "AGENTS.md"); err != nil {
		return nil, fmt.Errorf("read AGENTS.md: %w", err)
	} else if ok {
		if digestViol := CheckDigestBytes(agentsData, cfg, "AGENTS.md"); digestViol != nil && !cfg.IsWaived(digestViol.Rule, digestViol.Target) {
			viols = append(viols, *digestViol)
		}
	}
	return viols, nil
}

func applyBless(viols []model.Violation, dir, headRef string, cfg config.Config) ([]model.Violation, error) {
	headSHA, parentSHA, rawTrailers, err := source.CommitContext(dir, headRef)
	if err != nil {
		return nil, fmt.Errorf("commit context: %w", err)
	}
	var trailerBless []config.BlessOverride
	for _, raw := range rawTrailers {
		if override, ok := config.ParseBlessTrailer(raw); ok {
			trailerBless = append(trailerBless, override)
		}
	}
	return analyze.ApplyBless(viols, cfg, analyze.BlessContext{
		HeadSHA:      headSHA,
		ParentSHA:    parentSHA,
		TrailerBless: trailerBless,
	}), nil
}

type DiffResult struct {
	BaseRef    string             `json:"base_ref"`
	HeadRef    string             `json:"head_ref"`
	BaseReport model.Report       `json:"base_report"`
	HeadReport model.Report       `json:"head_report"`
	Violations []model.Violation  `json:"violations"`
	Files      []model.SourceFile `json:"-"`
}

func EvalDiff(opts DiffOpts) (DiffResult, error) {
	if opts.Base == "" {
		return DiffResult{}, fmt.Errorf("diff: --base is required")
	}
	cfg, err := config.Load(opts.Dir, opts.Config)
	if err != nil {
		return DiffResult{}, err
	}
	for _, prefix := range strings.Split(opts.FreezeCSV, ",") {
		if prefix = strings.TrimSpace(prefix); prefix != "" {
			cfg.Freeze = append(cfg.Freeze, config.FreezeRule{Path: prefix})
		}
	}
	baseFiles, err := source.LoadGitRef(opts.Dir, opts.Base, cfg.Exclude)
	if err != nil {
		return DiffResult{}, fmt.Errorf("load base: %w", err)
	}
	headFiles, err := loadSourceFiles(opts.Dir, opts.Head, cfg.Exclude)
	if err != nil {
		return DiffResult{}, fmt.Errorf("load head: %w", err)
	}
	baseRep := analyze.Analyze(baseFiles, cfg)
	headRep := analyze.Analyze(headFiles, cfg)
	viols := analyze.Diff(baseRep, headRep, cfg)
	viols, err = appendPRHistory(viols, prHistoryOpts{
		dir:     opts.Dir,
		baseRef: opts.Base,
		headRef: opts.Head,
		headRep: headRep,
		cfg:     cfg,
	})
	if err != nil {
		return DiffResult{}, err
	}
	contractViols, err := evaluateContractsAndDigest(opts, cfg)
	if err != nil {
		return DiffResult{}, err
	}
	viols = append(viols, contractViols...)
	viols, err = applyBless(viols, opts.Dir, opts.Head, cfg)
	if err != nil {
		return DiffResult{}, err
	}
	headLabel := opts.Head
	if headLabel == "" {
		headLabel = "WORKTREE"
	}
	return DiffResult{
		BaseRef:    opts.Base,
		HeadRef:    headLabel,
		BaseReport: baseRep,
		HeadReport: headRep,
		Violations: viols,
		Files:      headFiles,
	}, nil
}

func Diff(out io.Writer, opts DiffOpts) (int, error) {
	result, err := EvalDiff(opts)
	if err != nil {
		return 2, err
	}
	if err := render.Diff(out, render.DiffInput{
		Format:     opts.Format,
		BaseRef:    result.BaseRef,
		HeadRef:    result.HeadRef,
		BaseReport: result.BaseReport,
		HeadReport: result.HeadReport,
		Violations: result.Violations,
		Files:      result.Files,
		FailOnWarn: opts.FailOnWarn,
	}); err != nil {
		return 2, err
	}
	if model.ShouldFail(result.Violations, opts.FailOnWarn) {
		return 1, nil
	}
	return 0, nil
}
