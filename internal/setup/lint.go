package setup

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/veleno-dev/ratchet/internal/render"
)

type LintOptions struct {
	Dir      string
	Only     []string
	Fix      bool
	List     bool
	LookPath func(string) (string, error)
	RunCmd   func(dir string, args []string) (string, error)
	Out      io.Writer
}

type LintStep struct {
	ID      string
	Label   string
	Dir     string
	Command []string
	Display string
}

type LintStepResult struct {
	Step     LintStep
	Passed   bool
	Output   string
	Err      string
	Duration time.Duration
}

type LintResult struct {
	Info    RepoInfo
	Steps   []LintStep
	Results []LintStepResult
	Listed  bool
}

func (r LintResult) FailedCount() int {
	n := 0
	for _, item := range r.Results {
		if !item.Passed {
			n++
		}
	}
	return n
}

var knownLintIDs = map[string]bool{
	"go-fmt":         true,
	"go-vet":         true,
	"golangci-lint":  true,
	"ts-eslint":      true,
	"ts-oxlint":      true,
	"ts-biome":       true,
	"py-ruff":        true,
	"gd-gdlint":      true,
	"cpp-clang-tidy": true,
	"gh-actionlint":  true,
}

func RunLint(opts LintOptions) (LintResult, error) {
	if opts.Dir == "" {
		opts.Dir = "."
	}
	if opts.Out == nil {
		opts.Out = os.Stdout
	}
	if opts.LookPath == nil {
		opts.LookPath = exec.LookPath
	}
	if opts.RunCmd == nil {
		opts.RunCmd = defaultLintRunCmd
	}
	info, err := Detect(opts.Dir)
	if err != nil {
		return LintResult{}, err
	}
	steps, err := PlanLint(info, opts)
	if err != nil {
		return LintResult{}, err
	}
	res := LintResult{Info: info, Steps: steps, Listed: opts.List}
	if opts.List {
		renderLintList(opts.Out, steps)
		return res, nil
	}
	if len(steps) == 0 {
		renderLintEmpty(opts.Out)
		return res, nil
	}
	realRoot, err := resolveRoot(info.Root)
	if err != nil {
		return LintResult{}, err
	}
	color := render.UseColor(opts.Out)
	for _, step := range steps {
		item := executeLintStep(realRoot, step, opts)
		res.Results = append(res.Results, item)
		renderLintStepResult(opts.Out, item, color)
	}
	renderLintFooter(opts.Out, res, color)
	return res, nil
}

func PlanLint(info RepoInfo, opts LintOptions) ([]LintStep, error) {
	onlySet, err := parseLintFilter(opts.Only)
	if err != nil {
		return nil, err
	}
	var steps []LintStep
	if info.HasGo {
		steps = append(steps, planGoLintSteps(info, opts.Fix, onlySet)...)
	}
	if info.HasTS {
		steps = append(steps, planTSLintSteps(info, opts.Fix, onlySet)...)
	}
	if info.HasPython {
		steps = append(steps, planPyLintStep(info, opts.Fix))
	}
	if info.HasGDScript {
		steps = append(steps, LintStep{ID: "gd-gdlint", Label: "gd-gdlint", Dir: repoWorkDir(info, info.GDProjectDir), Command: []string{"gdlint", "."}})
	}
	if info.HasCPP {
		steps = append(steps, planCPPLintSteps(info, onlySet)...)
	}
	if info.HasWorkflows {
		steps = append(steps, LintStep{ID: "gh-actionlint", Label: "gh-actionlint", Dir: ".", Command: []string{"actionlint"}})
	}
	if len(onlySet) == 0 {
		return steps, nil
	}
	var filtered []LintStep
	for _, s := range steps {
		if onlySet[s.ID] {
			filtered = append(filtered, s)
		}
	}
	return filtered, nil
}

func parseLintFilter(raw []string) (map[string]bool, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	set := make(map[string]bool, len(raw))
	for _, entry := range raw {
		id := strings.TrimSpace(entry)
		if id == "" {
			continue
		}
		if !knownLintIDs[id] {
			return nil, fmt.Errorf("unknown linter %q", id)
		}
		set[id] = true
	}
	return set, nil
}

func planGoLintSteps(info RepoInfo, fix bool, only map[string]bool) []LintStep {
	dir := repoWorkDir(info, info.GoModDir)
	var steps []LintStep
	if goFiles := trackedGoFilesInDir(info.Root, dir); len(goFiles) > 0 {
		flag := "-l"
		if fix {
			flag = "-w"
		}
		cmd := append([]string{"gofmt", flag}, goFiles...)
		steps = append(steps, LintStep{
			ID: "go-fmt", Label: "go-fmt", Dir: dir, Command: cmd,
			Display: fmt.Sprintf("gofmt %s (%d files)", flag, len(goFiles)),
		})
	}
	steps = append(steps, LintStep{ID: "go-vet", Label: "go-vet", Dir: dir, Command: []string{"go", "vet", "./..."}})
	if only["golangci-lint"] || hasAnyFile(filepath.Join(info.Root, filepath.FromSlash(dir)), ".golangci.yml", ".golangci.yaml") {
		cmd := []string{"golangci-lint", "run", "./..."}
		if fix {
			cmd = append(cmd, "--fix")
		}
		steps = append(steps, LintStep{ID: "golangci-lint", Label: "golangci-lint", Dir: dir, Command: cmd})
	}
	return steps
}

func planTSLintSteps(info RepoInfo, fix bool, only map[string]bool) []LintStep {
	projects := info.TSProjects
	if len(projects) == 0 {
		projects = []TSProject{{Dir: ".", Manager: "npm", HasTS: info.HasTSCode}}
	}
	var steps []LintStep
	for _, proj := range projects {
		dir := repoWorkDir(info, proj.Dir)
		absDir := filepath.Join(info.Root, filepath.FromSlash(dir))
		steps = append(steps, detectTSProjectLinters(proj, dir, absDir, fix, only)...)
	}
	return steps
}

func detectTSProjectLinters(proj TSProject, dir, absDir string, fix bool, only map[string]bool) []LintStep {
	var steps []LintStep
	add := func(id string, args []string) {
		label := id
		if dir != "" && dir != "." {
			label = fmt.Sprintf("%s (%s)", id, dir)
		}
		steps = append(steps, LintStep{ID: id, Label: label, Dir: dir, Command: append(tsExecPrefix(proj.Manager), args...)})
	}
	if only["ts-biome"] || hasAnyFile(absDir, "biome.json", "biome.jsonc") {
		args := []string{"biome", "check", "."}
		if fix {
			args = []string{"biome", "check", "--write", "."}
		}
		add("ts-biome", args)
	}
	if only["ts-oxlint"] || hasAnyFile(absDir, ".oxlintrc.json") {
		args := []string{"oxlint", "."}
		if fix {
			args = []string{"oxlint", "--fix", "."}
		}
		add("ts-oxlint", args)
	}
	if only["ts-eslint"] || hasAnyFile(absDir, "eslint.config.js", "eslint.config.mjs", "eslint.config.cjs", "eslint.config.ts", ".eslintrc.json", ".eslintrc.js") {
		args := []string{"eslint", "."}
		if fix {
			args = []string{"eslint", "--fix", "."}
		}
		add("ts-eslint", args)
	}
	return steps
}

func tsExecPrefix(manager string) []string {
	switch manager {
	case "bun":
		return []string{"bunx"}
	case "pnpm":
		return []string{"pnpm", "exec"}
	case "yarn":
		return []string{"yarn"}
	default:
		return []string{"npx", "--no-install"}
	}
}

func planPyLintStep(info RepoInfo, fix bool) LintStep {
	cmd := []string{"ruff", "check", "."}
	if fix {
		cmd = append(cmd, "--fix")
	}
	return LintStep{ID: "py-ruff", Label: "py-ruff", Dir: repoWorkDir(info, info.PyProjectDir), Command: cmd}
}

func planCPPLintSteps(info RepoInfo, only map[string]bool) []LintStep {
	dir := repoWorkDir(info, ".")
	absDir := filepath.Join(info.Root, filepath.FromSlash(dir))
	if !only["cpp-clang-tidy"] && !hasAnyFile(absDir, "compile_commands.json", filepath.Join("build", "compile_commands.json")) {
		return nil
	}
	return []LintStep{{ID: "cpp-clang-tidy", Label: "cpp-clang-tidy", Dir: dir, Command: []string{"clang-tidy", "-p", "."}}}
}

func trackedGoFilesInDir(repoRoot, relDir string) []string {
	absDir := repoRoot
	if relDir != "" && relDir != "." {
		absDir = filepath.Join(repoRoot, filepath.FromSlash(relDir))
	}
	files, err := listTrackedFiles(absDir)
	if err != nil {
		return nil
	}
	var goFiles []string
	for _, rel := range files {
		if hasIgnoredSegment(rel) || path.Ext(rel) != ".go" {
			continue
		}
		if _, err := os.Stat(filepath.Join(absDir, filepath.FromSlash(rel))); err == nil {
			goFiles = append(goFiles, rel)
		}
	}
	sort.Strings(goFiles)
	return goFiles
}

func hasAnyFile(dir string, names ...string) bool {
	for _, name := range names {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return true
		}
	}
	return false
}

func executeLintStep(realRoot string, step LintStep, opts LintOptions) LintStepResult {
	start := time.Now()
	if len(step.Command) == 0 {
		return LintStepResult{Step: step, Err: "empty command"}
	}
	if !hasBinary(opts.LookPath, step.Command[0]) {
		return LintStepResult{
			Step: step, Duration: time.Since(start),
			Err: fmt.Sprintf("binary %q not found on PATH (run: ratchet setup --install-deps)", step.Command[0]),
		}
	}
	workDir, err := safeDepWorkDir(realRoot, step.Dir)
	if err != nil {
		return LintStepResult{Step: step, Duration: time.Since(start), Err: err.Error()}
	}
	output, err := opts.RunCmd(workDir, step.Command)
	dur := time.Since(start)
	trimmed := strings.TrimSpace(output)
	if err != nil {
		return LintStepResult{Step: step, Duration: dur, Output: trimmed, Err: err.Error()}
	}
	if step.ID == "go-fmt" && !opts.Fix && trimmed != "" {
		return LintStepResult{Step: step, Duration: dur, Output: trimmed, Err: "unformatted Go files (run: ratchet lint --fix)"}
	}
	return LintStepResult{Step: step, Passed: true, Duration: dur}
}

func defaultLintRunCmd(dir string, args []string) (string, error) {
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func renderLintList(out io.Writer, steps []LintStep) {
	if len(steps) == 0 {
		renderLintEmpty(out)
		return
	}
	for _, s := range steps {
		cmd := s.Display
		if cmd == "" {
			cmd = strings.Join(s.Command, " ")
		}
		fmt.Fprintf(out, "%-18s  %-14s  %s\n", s.Label, s.Dir, cmd)
	}
}

func renderLintEmpty(out io.Writer) {
	fmt.Fprintln(out, "PASS  0 linters configured (run: ratchet setup)")
}

func renderLintStepResult(out io.Writer, item LintStepResult, color bool) {
	badge := render.StyleANSI(color, "1;32", "PASS")
	if !item.Passed {
		badge = render.StyleANSI(color, "1;31", "FAIL")
	}
	dur := render.StyleANSI(color, "2", fmt.Sprintf("%.2fs", item.Duration.Seconds()))
	fmt.Fprintf(out, "%s  %-18s  %s\n", badge, item.Step.Label, dur)
	if item.Passed {
		return
	}
	if item.Output != "" {
		for _, line := range strings.Split(item.Output, "\n") {
			fmt.Fprintf(out, "  %s\n", line)
		}
	} else if item.Err != "" {
		fmt.Fprintf(out, "  %s\n", item.Err)
	}
}

func renderLintFooter(out io.Writer, res LintResult, color bool) {
	fmt.Fprintln(out)
	failed := res.FailedCount()
	total := len(res.Results)
	if failed == 0 {
		fmt.Fprintf(out, "%s  %d/%d linters\n", render.StyleANSI(color, "1;32", "PASS"), total, total)
		return
	}
	fmt.Fprintf(out, "%s  %d/%d linters failed\n", render.StyleANSI(color, "1;31", "FAIL"), failed, total)
}
