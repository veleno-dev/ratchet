package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/veleno-dev/ratchet/internal/model"
	"github.com/veleno-dev/ratchet/internal/render"
	"github.com/veleno-dev/ratchet/internal/run"
	"github.com/veleno-dev/ratchet/internal/setup"
	"github.com/veleno-dev/ratchet/internal/ui"
)

const version = "0.11.0"

func main() {
	if len(os.Args) < 2 {
		usage(os.Stdout)
		return
	}
	switch os.Args[1] {
	case "ui", "serve":
		os.Exit(cmdUI(os.Args[2:]))
	case "setup", "init":
		os.Exit(cmdSetup(os.Args[2:]))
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
	case "digest":
		os.Exit(cmdDigest(os.Args[2:]))
	case "version", "-v", "--version":
		fmt.Println("ratchet " + version)
	case "-h", "--help", "help":
		usage(os.Stdout)
	default:
		fmt.Fprintf(os.Stderr, "ratchet: unknown command %q\n\n", os.Args[1])
		usage(os.Stderr)
		os.Exit(2)
	}
}

func usage(w io.Writer) {
	fmt.Fprintf(w, `ratchet %s — architectural bloat ratchet for Go, TypeScript, and Python

Interactive inspector:
  ratchet ui [dir]              Open local web UI (--addr 127.0.0.1:0, --no-open)

Checks (CLI / CI):
  ratchet scan [dir]            Snapshot audit of files, complexity, and structural debt
  ratchet diff --base <ref>     PR gate: fail only on regressions introduced since base
  ratchet window [dir]          Sliding-window bloat watchdog (--commits 15 | --since 14d)

History & contracts:
  ratchet setup [dir]           Auto-detect tracked git files and install linters + CI
  ratchet replay [dir]          Sample git history for velocity, deletion %%, and trends
  ratchet chart <a.json ...>    Compare replay JSON files in a standalone HTML chart
  ratchet digest [dir]          Print, --write, or --check AGENTS.md contract block
  ratchet version               Print ratchet version

Run "ratchet <command> -h" for flags and output formats (text, pretty, plain, json, agent, github).
`, version)
}

func targetDir(fs *flag.FlagSet) string {
	if fs.NArg() > 0 {
		return fs.Arg(0)
	}
	return "."
}

func die(err error) int {
	fmt.Fprintln(os.Stderr, "ratchet:", err)
	return 2
}

func cmdUI(args []string) int {
	fs := flag.NewFlagSet("ui", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:0", "listen address (default: random localhost port)")
	noOpen := fs.Bool("no-open", false, "do not open the browser automatically")
	cfgPath := fs.String("config", "", "path to ratchet.yaml")
	fs.Parse(args)
	if err := ui.Serve(ui.Options{
		Dir:        targetDir(fs),
		ConfigPath: *cfgPath,
		Addr:       *addr,
		NoOpen:     *noOpen,
		Version:    version,
	}); err != nil {
		return die(err)
	}
	return 0
}

func cmdScan(args []string) int {
	fs := flag.NewFlagSet("scan", flag.ExitOnError)
	ref := fs.String("ref", "", "git ref to scan (default: working tree)")
	cfgPath := fs.String("config", "", "path to ratchet.yaml")
	format := fs.String("format", "text", "output format: text (auto-pretty on TTY), pretty, plain, json, agent, or github")
	failOnWarn := fs.Bool("fail-on-warn", false, "exit 1 when warnings are reported")
	showAll := fs.Bool("all", false, "expand all grouped warnings in pretty terminal output")
	fs.Parse(args)
	scanRes, err := run.EvalScan(run.ScanOpts{
		Dir:    targetDir(fs),
		Ref:    *ref,
		Config: *cfgPath,
	})
	if err != nil {
		return die(err)
	}
	if err := render.Scan(os.Stdout, render.ScanInput{
		Format:     *format,
		Label:      scanRes.Label,
		Report:     scanRes.Report,
		Violations: scanRes.Violations,
		Config:     scanRes.Config,
		FailOnWarn: *failOnWarn,
		ShowAll:    *showAll,
	}); err != nil {
		return die(err)
	}
	if model.ShouldFail(scanRes.Violations, *failOnWarn) {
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
	format := fs.String("format", "text", "output format: text (auto-pretty on TTY), pretty, plain, json, agent, or github")
	failOnWarn := fs.Bool("fail-on-warn", false, "exit 1 when warnings are reported")
	fs.Parse(args)
	code, err := run.Diff(os.Stdout, run.DiffOpts{
		Dir:        targetDir(fs),
		Base:       *baseRef,
		Head:       *headRef,
		FreezeCSV:  *freezeCSV,
		Config:     *cfgPath,
		Format:     *format,
		FailOnWarn: *failOnWarn,
	})
	if err != nil {
		return die(err)
	}
	return code
}

func cmdWindow(args []string) int {
	fs := flag.NewFlagSet("window", flag.ExitOnError)
	ref := fs.String("ref", "HEAD", "head git ref")
	baseRef := fs.String("base", "", "trunk base ref for PR gate mode")
	headRef := fs.String("head", "", "head git ref for PR gate mode (default: working tree)")
	commitsN := fs.Int("commits", 0, "sliding window size in first-parent merges (default from config or 15)")
	since := fs.String("since", "", "sliding window duration relative to ref (e.g. 14d, 2w, 72h)")
	cfgPath := fs.String("config", "", "path to ratchet.yaml")
	format := fs.String("format", "text", "output format: text (auto-pretty on TTY), pretty, plain, json, agent, or github")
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
	format := fs.String("format", "text", "output format: text (auto-pretty on TTY), pretty, plain, json, or html")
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
	if err := run.Chart(os.Stdout, *outPath, fs.Args()); err != nil {
		return die(err)
	}
	return 0
}

func cmdDigest(args []string) int {
	fs := flag.NewFlagSet("digest", flag.ExitOnError)
	writePath := fs.String("write", "", "write or update contract digest block in file")
	checkPath := fs.String("check", "", "exit 1 if contract digest block in file is missing or stale")
	cfgPath := fs.String("config", "", "path to ratchet.yaml")
	fs.Parse(args)
	code, err := run.Digest(os.Stdout, run.DigestOpts{
		Dir:       targetDir(fs),
		Config:    *cfgPath,
		WritePath: *writePath,
		CheckPath: *checkPath,
	})
	if err != nil {
		return die(err)
	}
	return code
}

func cmdSetup(args []string) int {
	fs := flag.NewFlagSet("setup", flag.ExitOnError)
	yes := fs.Bool("yes", false, "accept detected defaults without prompting")
	yesShort := fs.Bool("y", false, "shorthand for --yes")
	dryRun := fs.Bool("dry-run", false, "preview planned files without writing")
	force := fs.Bool("force", false, "overwrite existing files that differ")
	onlyCSV := fs.String("only", "", "comma-separated linter IDs to install")
	installDeps := fs.Bool("install-deps", false, "install missing linter dependencies without prompting")
	fs.Parse(args)
	var only []string
	if strings.TrimSpace(*onlyCSV) != "" {
		only = strings.Split(*onlyCSV, ",")
	}
	res, err := setup.Run(setup.Options{
		Dir:         targetDir(fs),
		Version:     version,
		Yes:         *yes || *yesShort,
		DryRun:      *dryRun,
		Force:       *force,
		Only:        only,
		Interactive: setup.IsTerminal(),
		InstallDeps: *installDeps,
		In:          os.Stdin,
		Out:         os.Stdout,
	})
	if err != nil {
		return die(err)
	}
	setup.RenderSummary(os.Stdout, res)
	if res.HasFailedDeps() {
		return 1
	}
	return 0
}
