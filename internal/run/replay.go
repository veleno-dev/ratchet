package run

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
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
	cache         map[string]model.Report
	winCommits    int
	winSince      time.Duration
	winSinceLabel string
}

func EvalReplay(opts ReplayOpts) (render.ReplayResult, error) {
	if opts.Check != "" && opts.Check != "window" {
		return render.ReplayResult{}, fmt.Errorf("replay: unknown --check %q (expected window)", opts.Check)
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
	prevSHA := ""
	seenFiles := map[string]bool{}
	for i, commit := range state.commits {
		if i != 0 && i != len(state.commits)-1 && i%opts.Step != 0 {
			continue
		}
		pt, err := state.evalPoint(i, commit, prevSHA, &res)
		if err != nil {
			return render.ReplayResult{}, err
		}
		recordBirthOrder(&res.FileOrder, seenFiles, pt.FileLOC)
		prevSHA = commit.SHA
		res.Points = append(res.Points, pt)
	}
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
			return [2]int{}, fmt.Errorf("replay: invalid --channels %q (expected 0..z or a-f)", raw)
		}
		return [2]int{n, n}, nil
	}
	a, okA := parseChannelIndex(left)
	b, okB := parseChannelIndex(right)
	if !okA || !okB || a > b {
		return [2]int{}, fmt.Errorf("replay: invalid --channels %q (expected a-b within 0..z)", raw)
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

func recordBirthOrder(order *[]string, seen map[string]bool, fileLOC map[string]int) {
	var fresh []string
	for f, loc := range fileLOC {
		if loc > 0 && !seen[f] {
			seen[f] = true
			fresh = append(fresh, f)
		}
	}
	sort.Strings(fresh)
	*order = append(*order, fresh...)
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
	state := &replayState{opts: opts, cfg: cfg}
	if opts.Check == "window" {
		state.winCommits, state.winSince, state.winSinceLabel, err = resolveWindow(opts.Commits, opts.Since, cfg)
		if err != nil {
			return nil, err
		}
		state.cache = map[string]model.Report{}
	}
	commits, err := source.CommitList(opts.Dir, opts.Ref, opts.Limit)
	if err != nil {
		return nil, err
	}
	state.commits = commits
	return state, nil
}

func (s *replayState) analyzeSHA(sha string) (model.Report, error) {
	if s.cache != nil {
		if rep, ok := s.cache[sha]; ok {
			return rep, nil
		}
	}
	files, err := source.LoadGitRef(s.opts.Dir, sha, s.cfg.Exclude)
	if err != nil {
		return model.Report{}, err
	}
	rep := analyze.Analyze(files, s.cfg)
	if s.cache != nil {
		s.cache[sha] = rep
	}
	return rep, nil
}

func (s *replayState) evalPoint(index int, commit source.CommitInfo, prevSHA string, res *render.ReplayResult) (render.ReplayPoint, error) {
	rep, err := s.analyzeSHA(commit.SHA)
	if err != nil {
		return render.ReplayPoint{}, err
	}
	_, maxCmd := rep.MaxCmdBin()
	viols := analyze.ScanViolations(rep, s.cfg)
	fileLOC := make(map[string]int, len(rep.FileLOC))
	for f, loc := range rep.FileLOC {
		fileLOC[f] = loc
	}
	pt := render.ReplayPoint{
		Index: index + 1, Date: commit.Date, Unix: commit.Unix, SHA: shortSHA(commit.SHA),
		ProdLOC: rep.ProdLOC, Dirs: len(rep.AllDirs), MaxCmdLOC: maxCmd,
		BigFiles: len(rep.BigFiles), GodTypes: len(rep.GodTypes),
		TestOnly: len(rep.TestOnlyTypes), Parallels: len(rep.Parallels), Unwired: len(rep.UnwiredPkgs),
		Errors: len(viols), FileLOC: fileLOC,
	}
	for _, fr := range s.cfg.Freeze {
		pt.FrozenLOC += rep.PrefixLOC(fr.Path)
	}
	if prevSHA != "" {
		if added, deleted, byFile, err := source.DiffFileNumstat(s.opts.Dir, prevSHA, commit.SHA, s.cfg.Exclude); err == nil {
			pt.Added, pt.Deleted = added, deleted
			if len(byFile) > 0 {
				pt.FileDelta = byFile
			}
			if added > 0 {
				pt.DelPct = (deleted * 100) / added
			}
			res.TotalAdded += added
			res.TotalDeleted += deleted
		}
	}
	if s.opts.Check == "window" {
		if err := s.evalWindowCheck(index, commit.SHA, rep, &pt, res); err != nil {
			return render.ReplayPoint{}, err
		}
	}
	return pt, nil
}

func (s *replayState) evalWindowCheck(index int, headSHA string, rep model.Report, pt *render.ReplayPoint, res *render.ReplayResult) error {
	baseIdx, count := source.WindowBaseIndex(s.commits, index, s.winCommits, s.winSince)
	if count < 1 {
		pt.Status = "SKIP"
		return nil
	}
	baseSHA := s.commits[baseIdx].SHA
	baseRep, err := s.analyzeSHA(baseSHA)
	if err != nil {
		return err
	}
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
	recordReplayAlert(pt, res, wrep.Violations)
	return nil
}

func recordReplayAlert(pt *render.ReplayPoint, res *render.ReplayResult, viols []model.Violation) {
	pt.Status = "ALERT"
	pt.AlertRules = map[string]int{}
	for _, v := range viols {
		pt.AlertRules[v.Rule]++
		res.WindowRuleCounts[v.Rule]++
	}
	res.AlertCheckpoints++
	if res.FirstAlert != nil {
		return
	}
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
