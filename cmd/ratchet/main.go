package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/veleno-dev/ratchet/internal/analyze"
	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
	"github.com/veleno-dev/ratchet/internal/render"
	"github.com/veleno-dev/ratchet/internal/run"
	"github.com/veleno-dev/ratchet/internal/source"
)

const version = "0.6.1"

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "scan":
		os.Exit(cmdScan(os.Args[2:]))
	case "diff":
		os.Exit(cmdDiff(os.Args[2:]))
	case "window":
		os.Exit(cmdWindow(os.Args[2:]))
	case "replay":
		os.Exit(cmdReplay(os.Args[2:]))
	case "chart":
		os.Exit(cmdChart(os.Args[2:]))
	case "version", "-v", "--version":
		fmt.Println("ratchet " + version)
	case "-h", "--help", "help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "ratchet: unknown command %q\n", os.Args[1])
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `ratchet — architectural bloat ratchet for Go, TypeScript, and Python

Usage:
  ratchet scan   [--ref <ref>] [--config <path>] [--format text|json|agent|github] [--fail-on-warn] [dir]
  ratchet diff   --base <ref> [--head <ref>] [--freeze csv] [--config <path>] [--format text|json|agent|github] [--fail-on-warn] [dir]
  ratchet window [--ref <ref>] [--base <ref> [--head <ref>]] [--commits N] [--since D] [--config <path>] [--format text|json|agent|github] [--fail-on-warn] [dir]
  ratchet replay [--ref <ref>] [--step N] [--limit N] [--check window] [--commits N] [--since D] [--ma N] [--name <label>] [--config <path>] [--format text|json|html] [dir]
  ratchet chart  [--out <file>] <replay1.json> [replay2.json ...]
  ratchet version`)
}

func targetDir(fs *flag.FlagSet) string {
	if fs.NArg() > 0 {
		return fs.Arg(0)
	}
	return "."
}

func loadFiles(dir, ref string, excludes []string) ([]model.SourceFile, error) {
	if ref != "" {
		return source.LoadGitRef(dir, ref, excludes)
	}
	return source.LoadDir(dir, excludes)
}

func die(err error) int {
	fmt.Fprintln(os.Stderr, "ratchet:", err)
	return 2
}

func cmdScan(args []string) int {
	fs := flag.NewFlagSet("scan", flag.ExitOnError)
	ref := fs.String("ref", "", "git ref to scan (default: working tree)")
	cfgPath := fs.String("config", "", "path to ratchet.yaml")
	format := fs.String("format", "text", "output format: text, json, agent, or github")
	failOnWarn := fs.Bool("fail-on-warn", false, "exit 1 when warnings are reported")
	fs.Parse(args)
	dir := targetDir(fs)
	cfg, err := config.Load(dir, *cfgPath)
	if err != nil {
		return die(err)
	}
	files, err := loadFiles(dir, *ref, cfg.Exclude)
	if err != nil {
		return die(err)
	}
	rep := analyze.Analyze(files, cfg)
	viols := analyze.ScanViolations(rep, cfg)
	label := dir
	if *ref != "" {
		label = dir + "@" + *ref
	}
	if err := render.Scan(os.Stdout, render.ScanInput{
		Format:     *format,
		Label:      label,
		Report:     rep,
		Violations: viols,
		Config:     cfg,
		FailOnWarn: *failOnWarn,
	}); err != nil {
		return die(err)
	}
	if model.ShouldFail(viols, *failOnWarn) {
		return 1
	}
	return 0
}

func cmdDiff(args []string) int {
	fs := flag.NewFlagSet("diff", flag.ExitOnError)
	baseRef := fs.String("base", "", "base git ref (required)")
	headRef := fs.String("head", "", "head git ref (default: working tree)")
	freezeCSV := fs.String("freeze", "", "extra comma-separated frozen path prefixes")
	cfgPath := fs.String("config", "", "path to ratchet.yaml")
	format := fs.String("format", "text", "output format: text, json, agent, or github")
	failOnWarn := fs.Bool("fail-on-warn", false, "exit 1 when warnings are reported")
	fs.Parse(args)
	if *baseRef == "" {
		return die(fmt.Errorf("diff: --base is required"))
	}
	dir := targetDir(fs)
	cfg, err := config.Load(dir, *cfgPath)
	if err != nil {
		return die(err)
	}
	for _, p := range strings.Split(*freezeCSV, ",") {
		if p = strings.TrimSpace(p); p != "" {
			cfg.Freeze = append(cfg.Freeze, config.FreezeRule{Path: p})
		}
	}
	baseFiles, err := source.LoadGitRef(dir, *baseRef, cfg.Exclude)
	if err != nil {
		return die(fmt.Errorf("load base: %w", err))
	}
	headFiles, err := loadFiles(dir, *headRef, cfg.Exclude)
	if err != nil {
		return die(fmt.Errorf("load head: %w", err))
	}
	baseRep := analyze.Analyze(baseFiles, cfg)
	headRep := analyze.Analyze(headFiles, cfg)
	viols := analyze.Diff(baseRep, headRep, cfg)
	headLabel := *headRef
	if headLabel == "" {
		headLabel = "WORKTREE"
	}
	if err := render.Diff(os.Stdout, render.DiffInput{
		Format:     *format,
		BaseRef:    *baseRef,
		HeadRef:    headLabel,
		BaseReport: baseRep,
		HeadReport: headRep,
		Violations: viols,
		FailOnWarn: *failOnWarn,
	}); err != nil {
		return die(err)
	}
	if model.ShouldFail(viols, *failOnWarn) {
		return 1
	}
	return 0
}

func cmdWindow(args []string) int {
	fs := flag.NewFlagSet("window", flag.ExitOnError)
	ref := fs.String("ref", "HEAD", "head git ref")
	baseRef := fs.String("base", "", "trunk base ref for PR gate mode")
	headRef := fs.String("head", "", "head git ref for PR gate mode (default: working tree)")
	commitsN := fs.Int("commits", 0, "sliding window size in first-parent merges (default from config or 15)")
	since := fs.String("since", "", "sliding window duration relative to ref (e.g. 14d, 2w, 72h)")
	cfgPath := fs.String("config", "", "path to ratchet.yaml")
	format := fs.String("format", "text", "output format: text, json, agent, or github")
	failOnWarn := fs.Bool("fail-on-warn", false, "exit 1 when warnings are reported")
	fs.Parse(args)
	code, err := run.Window(os.Stdout, run.WindowOpts{
		Dir:        targetDir(fs),
		Ref:        *ref,
		Base:       *baseRef,
		Head:       *headRef,
		Commits:    *commitsN,
		Since:      *since,
		Config:     *cfgPath,
		Format:     *format,
		FailOnWarn: *failOnWarn,
	})
	if err != nil {
		return die(err)
	}
	return code
}

func cmdReplay(args []string) int {
	fs := flag.NewFlagSet("replay", flag.ExitOnError)
	ref := fs.String("ref", "HEAD", "git ref to replay")
	step := fs.Int("step", 10, "sample every N first-parent commits")
	limit := fs.Int("limit", 100, "max commits to inspect (0 = full history)")
	check := fs.String("check", "", "optional check per checkpoint: window")
	commitsN := fs.Int("commits", 0, "window size in commits when --check window")
	since := fs.String("since", "", "window duration when --check window (e.g. 14d, 2w)")
	ma := fs.Int("ma", 3, "moving average window size in checkpoints")
	name := fs.String("name", "", "repo label for trends and HTML charts")
	cfgPath := fs.String("config", "", "path to ratchet.yaml")
	format := fs.String("format", "text", "output format: text, json, or html")
	fs.Parse(args)
	code, err := run.Replay(os.Stdout, run.ReplayOpts{
		Dir:     targetDir(fs),
		Ref:     *ref,
		Step:    *step,
		Limit:   *limit,
		Check:   *check,
		Commits: *commitsN,
		Since:   *since,
		Config:  *cfgPath,
		Format:  *format,
		MA:      *ma,
		Name:    *name,
	})
	if err != nil {
		return die(err)
	}
	return code
}

func cmdChart(args []string) int {
	fs := flag.NewFlagSet("chart", flag.ExitOnError)
	outPath := fs.String("out", "", "output HTML file (default: stdout)")
	fs.Parse(args)
	if fs.NArg() == 0 {
		return die(fmt.Errorf("chart: provide at least one replay JSON file"))
	}
	results := make([]render.ReplayResult, 0, fs.NArg())
	for _, p := range fs.Args() {
		raw, err := os.ReadFile(p)
		if err != nil {
			return die(err)
		}
		var res render.ReplayResult
		if err := json.Unmarshal(raw, &res); err != nil {
			return die(fmt.Errorf("chart: parse %s: %w", p, err))
		}
		if strings.TrimSpace(res.Repo) == "" {
			res.Repo = strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
		}
		if res.MAWindow == 0 && len(res.Points) >= 2 {
			render.ComputeReplayTrends(&res, 3)
		}
		results = append(results, res)
	}
	var w io.Writer = os.Stdout
	if *outPath != "" {
		f, err := os.Create(*outPath)
		if err != nil {
			return die(err)
		}
		defer f.Close()
		w = f
	}
	if err := render.RenderChartHTML(w, results); err != nil {
		return die(err)
	}
	return 0
}
