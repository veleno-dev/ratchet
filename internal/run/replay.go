package run

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/veleno-dev/ratchet/internal/analyze"
	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
	"github.com/veleno-dev/ratchet/internal/render"
	"github.com/veleno-dev/ratchet/internal/source"
)

type ReplayOpts struct {
	Dir      string
	Ref      string
	Step     int
	Limit    int
	Check    string
	Commits  int
	Since    string
	Config   string
	Format   string
	MA       int
	Name     string
	Channels string
}

type replayState struct {
	opts          ReplayOpts
	cfg           config.Config
	commits       []source.CommitInfo
	disk          *replayDiskCache
	reports       map[string]model.Report
	winCommits    int
	winSince      time.Duration
	winSinceLabel string
}

func EvalReplay(opts ReplayOpts) (render.ReplayResult, error) {
	if opts.Check != "" && opts.Check != "window" {
		return render.ReplayResult{}, fmt.Errorf("waterfall: unknown --check %q (expected window)", opts.Check)
	}
	if opts.Step < 1 {
		opts.Step = 1
	}
	if opts.Ref == "" {
		opts.Ref = "HEAD"
	}
	state, err := initReplayState(opts)
	if err != nil {
		return render.ReplayResult{}, err
	}
	chRange, err := parseChannelRange(opts.Channels)
	if err != nil {
		return render.ReplayResult{}, err
	}
	res := render.ReplayResult{
		Repo:         resolveRepoName(opts.Dir, opts.Name),
		Ref:          opts.Ref,
		Check:        opts.Check,
		ChannelRange: chRange,
	}
	if opts.Check == "window" {
		res.WindowRuleCounts = map[string]int{}
	}
	selected := selectReplayIndices(len(state.commits), opts.Step)
	if opts.Check == "window" {
		if err := state.preloadWindowReports(selected); err != nil {
			return render.ReplayResult{}, err
		}
	}
	points, err := state.evalSelectedPoints(selected)
	if err != nil {
		return render.ReplayResult{}, err
	}
	res.Points = points
	aggregateReplayPoints(&res)
	finalizeReplayTotals(&res, opts.MA)
	return res, nil
}

const channelAlphabet = "0123456789abcdefghijklmnopqrstuvwxyz"

func parseChannelRange(raw string) ([2]int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return [2]int{}, nil
	}
	left, right, ok := strings.Cut(raw, "-")
	if !ok {
		n, valid := parseChannelIndex(raw)
		if !valid {
			return [2]int{}, fmt.Errorf("waterfall: invalid --channels %q (expected 0..z or a-f)", raw)
		}
		return [2]int{n, n}, nil
	}
	a, okA := parseChannelIndex(left)
	b, okB := parseChannelIndex(right)
	if !okA || !okB || a > b {
		return [2]int{}, fmt.Errorf("waterfall: invalid --channels %q (expected a-b within 0..z)", raw)
	}
	return [2]int{a, b}, nil
}

func parseChannelIndex(raw string) (int, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if len(s) != 1 {
		return 0, false
	}
	idx := strings.IndexByte(channelAlphabet, s[0])
	if idx < 0 {
		return 0, false
	}
	return idx + 1, true
}

func Replay(out io.Writer, opts ReplayOpts) (int, error) {
	res, err := EvalReplay(opts)
	if err != nil {
		return 2, err
	}
	if err := render.Replay(out, opts.Format, res); err != nil {
		return 2, err
	}
	return 0, nil
}

func initReplayState(opts ReplayOpts) (*replayState, error) {
	cfg, err := config.Load(opts.Dir, opts.Config)
	if err != nil {
		return nil, err
	}
	state := &replayState{
		opts: opts,
		cfg:  cfg,
		disk: openReplayCache(cfg),
	}
	if opts.Check == "window" {
		state.winCommits, state.winSince, state.winSinceLabel, err = resolveWindow(opts.Commits, opts.Since, cfg)
		if err != nil {
			return nil, err
		}
	}
	commits, err := source.CommitList(opts.Dir, opts.Ref, opts.Limit)
	if err != nil {
		return nil, err
	}
	state.commits = commits
	return state, nil
}

func (s *replayState) analyzeSHA(sha string) (model.Report, error) {
	files, err := source.LoadGitRef(s.opts.Dir, sha, s.cfg.Exclude)
	if err != nil {
		return model.Report{}, err
	}
	return analyze.Analyze(files, s.cfg), nil
}

func (s *replayState) preloadWindowReports(selected []int) error {
	seen := make(map[string]bool, len(selected)*2)
	var shas []string
	addSHA := func(sha string) {
		if !seen[sha] {
			seen[sha] = true
			shas = append(shas, sha)
		}
	}
	for _, idx := range selected {
		addSHA(s.commits[idx].SHA)
		baseIdx, count := source.WindowBaseIndex(s.commits, idx, s.winCommits, s.winSince)
		if count >= 1 {
			addSHA(s.commits[baseIdx].SHA)
		}
	}
	results := make([]model.Report, len(shas))
	if err := runParallel(len(shas), func(i int) error {
		rep, err := s.analyzeSHA(shas[i])
		if err != nil {
			return err
		}
		results[i] = rep
		return nil
	}); err != nil {
		return err
	}
	s.reports = make(map[string]model.Report, len(shas))
	for i, sha := range shas {
		s.reports[sha] = results[i]
	}
	return nil
}

func (s *replayState) evalSelectedPoints(selected []int) ([]render.ReplayPoint, error) {
	points := make([]render.ReplayPoint, len(selected))
	err := runParallel(len(selected), func(pos int) error {
		idx := selected[pos]
		prevSHA := ""
		if pos > 0 {
			prevSHA = s.commits[selected[pos-1]].SHA
		}
		pt, err := s.evalPoint(idx, s.commits[idx], prevSHA)
		if err != nil {
			return err
		}
		points[pos] = pt
		return nil
	})
	if err != nil {
		return nil, err
	}
	return points, nil
}

func (s *replayState) loadOrComputeSnapshot(sha string) (commitSnapshot, error) {
	if s.reports != nil {
		if rep, ok := s.reports[sha]; ok {
			snap := snapshotFromReport(rep, s.cfg)
			s.disk.saveSnapshot(sha, snap)
			return snap, nil
		}
	}
	if snap, ok := s.disk.loadSnapshot(sha); ok {
		return snap, nil
	}
	rep, err := s.analyzeSHA(sha)
	if err != nil {
		return commitSnapshot{}, err
	}
	snap := snapshotFromReport(rep, s.cfg)
	s.disk.saveSnapshot(sha, snap)
	return snap, nil
}

func (s *replayState) loadOrComputeDiff(fromSHA, toSHA string) (diffSnapshot, bool) {
	if diff, ok := s.disk.loadDiff(fromSHA, toSHA); ok {
		return diff, true
	}
	added, deleted, byFile, err := source.DiffFileNumstat(s.opts.Dir, fromSHA, toSHA, s.cfg.Exclude)
	if err != nil {
		return diffSnapshot{}, false
	}
	diff := diffSnapshot{Added: added, Deleted: deleted, ByFile: byFile}
	s.disk.saveDiff(fromSHA, toSHA, diff)
	return diff, true
}

func (s *replayState) evalPoint(index int, commit source.CommitInfo, prevSHA string) (render.ReplayPoint, error) {
	snap, err := s.loadOrComputeSnapshot(commit.SHA)
	if err != nil {
		return render.ReplayPoint{}, err
	}
	pt := render.ReplayPoint{
		Index:   index + 1,
		Date:    commit.Date,
		Unix:    commit.Unix,
		SHA:     shortSHA(commit.SHA),
		Subject: commit.Subject,
	}
	applySnapshotToPoint(&pt, snap)
	if prevSHA != "" {
		if diff, ok := s.loadOrComputeDiff(prevSHA, commit.SHA); ok {
			pt.Added, pt.Deleted = diff.Added, diff.Deleted
			if len(diff.ByFile) > 0 {
				pt.FileDelta = diff.ByFile
			}
			if diff.Added > 0 {
				pt.DelPct = (diff.Deleted * 100) / diff.Added
			}
		}
	}
	if s.opts.Check == "window" {
		if err := s.evalWindowCheck(index, commit.SHA, s.reports[commit.SHA], &pt); err != nil {
			return render.ReplayPoint{}, err
		}
	}
	return pt, nil
}

func (s *replayState) evalWindowCheck(index int, headSHA string, rep model.Report, pt *render.ReplayPoint) error {
	baseIdx, count := source.WindowBaseIndex(s.commits, index, s.winCommits, s.winSince)
	if count < 1 {
		pt.Status = "SKIP"
		return nil
	}
	baseSHA := s.commits[baseIdx].SHA
	baseRep := s.reports[baseSHA]
	gitStats, err := source.WindowNumstat(s.opts.Dir, baseSHA, headSHA, s.cfg.Exclude)
	if err != nil {
		return err
	}
	wrep := analyze.EvaluateWindow(baseRep, rep, analyze.WindowStats{
		BaseSHA:           shortSHA(baseSHA),
		HeadSHA:           shortSHA(headSHA),
		Commits:           count,
		RequestedCommits:  s.winCommits,
		Since:             s.winSinceLabel,
		Added:             gitStats.Added,
		Deleted:           gitStats.Deleted,
		FileGrowthCommits: gitStats.FileGrowthCommits,
	}, s.cfg)
	pt.BaseSHA = shortSHA(baseSHA)
	pt.WinCommits = count
	if len(wrep.Violations) == 0 {
		pt.Status = "PASS"
		return nil
	}
	pt.Status = "ALERT"
	pt.AlertRules = map[string]int{}
	for _, v := range wrep.Violations {
		pt.AlertRules[v.Rule]++
	}
	return nil
}

func aggregateReplayPoints(res *render.ReplayResult) {
	for _, pt := range res.Points {
		res.TotalAdded += pt.Added
		res.TotalDeleted += pt.Deleted
		if pt.Status != "ALERT" {
			continue
		}
		for rule, count := range pt.AlertRules {
			res.WindowRuleCounts[rule] += count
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

func finalizeReplayTotals(res *render.ReplayResult, ma int) {
	if res.TotalAdded > 0 {
		res.TotalDelPct = (res.TotalDeleted * 100) / res.TotalAdded
	}
	if res.TotalAdded >= 10000 && res.TotalDelPct < 10 {
		res.BloatAlert = true
		res.AlertReason = fmt.Sprintf("sustained additive bloat: +%d / -%d prod LOC (%d%% deletion < 10%%)",
			res.TotalAdded, res.TotalDeleted, res.TotalDelPct)
	}
	render.ComputeReplayTrends(res, ma)
}

func resolveRepoName(dir, explicit string) string {
	if trimmed := strings.TrimSpace(explicit); trimmed != "" {
		return trimmed
	}
	if abs, err := filepath.Abs(dir); err == nil {
		return filepath.Base(abs)
	}
	return filepath.Base(dir)
}

func Chart(w io.Writer, outPath string, paths []string) error {
	if len(paths) == 0 {
		return fmt.Errorf("chart: provide at least one replay JSON file")
	}
	results := make([]render.ReplayResult, 0, len(paths))
	for _, p := range paths {
		res, err := loadReplayJSON(p)
		if err != nil {
			return err
		}
		results = append(results, res)
	}
	if outPath != "" {
		return writeChartFile(outPath, results)
	}
	return render.RenderChartHTML(w, results)
}

func loadReplayJSON(p string) (render.ReplayResult, error) {
	raw, err := os.ReadFile(p)
	if err != nil {
		return render.ReplayResult{}, err
	}
	var res render.ReplayResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return render.ReplayResult{}, fmt.Errorf("chart: parse %s: %w", p, err)
	}
	if strings.TrimSpace(res.Repo) == "" {
		res.Repo = strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
	}
	if res.MAWindow == 0 && len(res.Points) >= 2 {
		render.ComputeReplayTrends(&res, 3)
	}
	return res, nil
}

func writeChartFile(outPath string, results []render.ReplayResult) error {
	file, err := os.Create(outPath)
	if err != nil {
		return err
	}
	if err := render.RenderChartHTML(file, results); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}
