package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/veleno-dev/ratchet/internal/analyze"
	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
	"github.com/veleno-dev/ratchet/internal/render"
	"github.com/veleno-dev/ratchet/internal/source"
)

const version = "0.1.1"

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
	case "replay":
		os.Exit(cmdReplay(os.Args[2:]))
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
  ratchet scan   [--ref <ref>] [--config <path>] [--format text|json|agent|github] [dir]
  ratchet diff   --base <ref> [--head <ref>] [--freeze csv] [--config <path>] [--format text|json|agent|github] [dir]
  ratchet replay [--ref <ref>] [--step N] [--limit N] [--config <path>] [--format text|json] [dir]
  ratchet version`)
}

func loadFiles(dir, ref string, excludes []string) ([]model.SourceFile, error) {
	if ref != "" {
		return source.LoadGitRef(dir, ref, excludes)
	}
	return source.LoadDir(dir, excludes)
}

func cmdScan(args []string) int {
	fs := flag.NewFlagSet("scan", flag.ExitOnError)
	ref := fs.String("ref", "", "git ref to scan (default: working tree)")
	cfgPath := fs.String("config", "", "path to ratchet.yaml")
	format := fs.String("format", "text", "output format: text, json, agent, or github")
	fs.Parse(args)

	dir := "."
	if fs.NArg() > 0 {
		dir = fs.Arg(0)
	}
	cfg, err := config.Load(dir, *cfgPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "ratchet:", err)
		return 2
	}
	files, err := loadFiles(dir, *ref, cfg.Exclude)
	if err != nil {
		fmt.Fprintln(os.Stderr, "ratchet:", err)
		return 2
	}
	rep := analyze.Analyze(files, cfg)
	viols := analyze.ScanViolations(rep, cfg)
	label := dir
	if *ref != "" {
		label = dir + "@" + *ref
	}
	if err := render.Scan(os.Stdout, *format, label, rep, viols, cfg); err != nil {
		fmt.Fprintln(os.Stderr, "ratchet:", err)
		return 2
	}
	if len(viols) > 0 {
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
	fs.Parse(args)

	if *baseRef == "" {
		fmt.Fprintln(os.Stderr, "ratchet diff: --base is required")
		return 2
	}
	dir := "."
	if fs.NArg() > 0 {
		dir = fs.Arg(0)
	}
	cfg, err := config.Load(dir, *cfgPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "ratchet:", err)
		return 2
	}
	for _, p := range strings.Split(*freezeCSV, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			cfg.Freeze = append(cfg.Freeze, config.FreezeRule{Path: p})
		}
	}

	baseFiles, err := source.LoadGitRef(dir, *baseRef, cfg.Exclude)
	if err != nil {
		fmt.Fprintln(os.Stderr, "ratchet: load base:", err)
		return 2
	}
	headFiles, err := loadFiles(dir, *headRef, cfg.Exclude)
	if err != nil {
		fmt.Fprintln(os.Stderr, "ratchet: load head:", err)
		return 2
	}

	baseRep := analyze.Analyze(baseFiles, cfg)
	headRep := analyze.Analyze(headFiles, cfg)
	viols := analyze.Diff(baseRep, headRep, cfg)
	headLabel := *headRef
	if headLabel == "" {
		headLabel = "WORKTREE"
	}
	if err := render.Diff(os.Stdout, *format, *baseRef, headLabel, baseRep, headRep, viols); err != nil {
		fmt.Fprintln(os.Stderr, "ratchet:", err)
		return 2
	}
	if len(viols) > 0 {
		return 1
	}
	return 0
}

func cmdReplay(args []string) int {
	fs := flag.NewFlagSet("replay", flag.ExitOnError)
	ref := fs.String("ref", "HEAD", "git ref to replay")
	step := fs.Int("step", 10, "sample every N first-parent commits")
	limit := fs.Int("limit", 100, "max commits to inspect")
	cfgPath := fs.String("config", "", "path to ratchet.yaml")
	format := fs.String("format", "text", "output format: text, json, agent, or github")
	fs.Parse(args)

	dir := "."
	if fs.NArg() > 0 {
		dir = fs.Arg(0)
	}
	if *step < 1 {
		*step = 1
	}
	cfg, err := config.Load(dir, *cfgPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "ratchet:", err)
		return 2
	}
	commits, err := source.CommitList(dir, *ref, *limit)
	if err != nil {
		fmt.Fprintln(os.Stderr, "ratchet:", err)
		return 2
	}

	var res render.ReplayResult
	prevSHA := ""
	for i, c := range commits {
		if i != 0 && i != len(commits)-1 && i%*step != 0 {
			continue
		}
		files, err := source.LoadGitRef(dir, c.SHA, cfg.Exclude)
		if err != nil {
			fmt.Fprintln(os.Stderr, "ratchet:", err)
			return 2
		}
		rep := analyze.Analyze(files, cfg)
		_, maxCmd := rep.MaxCmdBin()
		pt := render.ReplayPoint{
			Index:     i + 1,
			Date:      c.Date,
			SHA:       c.SHA[:min(7, len(c.SHA))],
			ProdLOC:   rep.ProdLOC,
			Dirs:      len(rep.AllDirs),
			MaxCmdLOC: maxCmd,
			BigFiles:  len(rep.BigFiles),
			GodTypes:  len(rep.GodTypes),
			TestOnly:  len(rep.TestOnlyTypes),
			Parallels: len(rep.Parallels),
			Unwired:   len(rep.UnwiredPkgs),
		}
		for _, fr := range cfg.Freeze {
			pt.FrozenLOC += rep.PrefixLOC(fr.Path)
		}
		if prevSHA != "" {
			a, d, err := source.DiffNumstat(dir, prevSHA, c.SHA, cfg.Exclude)
			if err == nil {
				pt.Added = a
				pt.Deleted = d
				if a > 0 {
					pt.DelPct = (d * 100) / a
				}
				res.TotalAdded += a
				res.TotalDeleted += d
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

	if err := render.Replay(os.Stdout, *format, res); err != nil {
		fmt.Fprintln(os.Stderr, "ratchet:", err)
		return 2
	}
	return 0
}
