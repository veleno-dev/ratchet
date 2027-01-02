package setup

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path"
	"path/filepath"
	"strings"

	"github.com/veleno-dev/ratchet/internal/render"
)

type DepStatus string

const (
	DepInstalled DepStatus = "installed"
	DepSkipped   DepStatus = "skipped"
	DepManual    DepStatus = "manual"
	DepPlanned   DepStatus = "planned"
	DepFailed    DepStatus = "failed"
)

type DepStep struct {
	SourceID   string
	Label      string
	Dir        string
	Command    []string
	ManualHint string
}

type DepResult struct {
	Step   DepStep
	Status DepStatus
	Err    string
}

func PlanDeps(info RepoInfo, opts []Option, lookPath func(string) (string, error)) []DepStep {
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	baseDir := info.TargetDir
	if baseDir == "" {
		baseDir = info.Root
	}
	var steps []DepStep
	for _, opt := range opts {
		if !opt.Enabled {
			continue
		}
		steps = append(steps, planOptionDeps(info, baseDir, opt.ID, lookPath)...)
	}
	return steps
}

func (res Result) HasFailedDeps() bool {
	for _, dep := range res.Deps {
		if dep.Status == DepFailed {
			return true
		}
	}
	return false
}

type tsDepSpec struct {
	optionID string
	tool     string
	required func(TSProject) []string
}

func planOptionDeps(info RepoInfo, baseDir, optionID string, lookPath func(string) (string, error)) []DepStep {
	switch optionID {
	case "ts-eslint":
		return planTSDeps(info, baseDir, tsDepSpec{optionID: optionID, tool: "eslint", required: eslintRequiredPackages}, lookPath)
	case "ts-oxlint":
		return planTSDeps(info, baseDir, tsDepSpec{optionID: optionID, tool: "oxlint", required: func(TSProject) []string { return []string{"oxlint"} }}, lookPath)
	case "ts-biome":
		return planTSDeps(info, baseDir, tsDepSpec{optionID: optionID, tool: "biome", required: func(TSProject) []string { return []string{"@biomejs/biome"} }}, lookPath)
	}
	return planBinaryDep(optionID, lookPath)
}

type binaryDepSpec struct {
	binary string
	label  string
	cmd    []string
	manual string
}

func planBinaryDep(optionID string, lookPath func(string) (string, error)) []DepStep {
	specs := map[string]binaryDepSpec{
		"golangci-lint":  {binary: "golangci-lint", label: "golangci-lint", cmd: []string{"go", "install", "github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest"}},
		"py-ruff":        {binary: "ruff", label: "ruff", cmd: pythonToolCommand(lookPath, "ruff"), manual: "install ruff via uv, pipx, or pip"},
		"gd-gdlint":      {binary: "gdlint", label: "gdlint", cmd: pythonToolCommand(lookPath, "gdtoolkit"), manual: "install gdtoolkit via uv, pipx, or pip"},
		"gh-actionlint":  {binary: "actionlint", label: "actionlint", cmd: []string{"go", "install", "github.com/rhysd/actionlint/cmd/actionlint@latest"}},
		"cpp-clang-tidy": {binary: "clang-tidy", label: "clang-tidy", manual: "install clang-tidy via your system package manager"},
	}
	spec, ok := specs[optionID]
	if !ok || hasBinary(lookPath, spec.binary) {
		return nil
	}
	return []DepStep{resolveDepStep(DepStep{SourceID: optionID, Label: spec.label, Dir: ".", Command: spec.cmd, ManualHint: spec.manual}, lookPath)}
}

func resolveDepStep(step DepStep, lookPath func(string) (string, error)) DepStep {
	if len(step.Command) == 0 {
		return step
	}
	if hasBinary(lookPath, step.Command[0]) {
		step.ManualHint = ""
		return step
	}
	step.ManualHint = fmt.Sprintf("%s not found on PATH; run: %s", step.Command[0], formatDepCommand(step))
	step.Command = nil
	return step
}

func planTSDeps(info RepoInfo, baseDir string, spec tsDepSpec, lookPath func(string) (string, error)) []DepStep {
	var steps []DepStep
	for _, proj := range info.TSProjects {
		missing, ok := missingTSPackages(baseDir, proj, spec.required(proj))
		if !ok || len(missing) == 0 {
			continue
		}
		dir := repoWorkDir(info, proj.Dir)
		label := spec.tool
		if dir != "" && dir != "." {
			label = fmt.Sprintf("%s (%s)", spec.tool, dir)
		}
		steps = append(steps, resolveDepStep(DepStep{
			SourceID: spec.optionID,
			Label:    label,
			Dir:      dir,
			Command:  tsAddDevCommand(proj.Manager, missing),
		}, lookPath))
	}
	return steps
}

func eslintRequiredPackages(proj TSProject) []string {
	pkgs := []string{"eslint", "@eslint/js"}
	if proj.HasTS {
		pkgs = append(pkgs, "typescript-eslint")
	}
	if proj.HasSolid {
		pkgs = append(pkgs, "eslint-plugin-solid")
	}
	if proj.HasReact {
		pkgs = append(pkgs, "eslint-plugin-react-hooks")
	}
	return pkgs
}

func missingTSPackages(baseDir string, proj TSProject, required []string) ([]string, bool) {
	pkgPath := path.Join(proj.Dir, "package.json")
	data, err := readContainedFile(baseDir, pkgPath)
	if err != nil {
		return nil, false
	}
	var pkg packageJSON
	if err := json.Unmarshal(data, &pkg); err != nil {
		return nil, false
	}
	var missing []string
	for _, name := range required {
		if !hasDep(pkg, name) {
			missing = append(missing, name)
		}
	}
	return missing, true
}

func tsAddDevCommand(manager string, pkgs []string) []string {
	switch strings.ToLower(strings.TrimSpace(manager)) {
	case "bun":
		return append([]string{"bun", "add", "-d"}, pkgs...)
	case "pnpm":
		return append([]string{"pnpm", "add", "-D"}, pkgs...)
	case "yarn":
		return append([]string{"yarn", "add", "-D"}, pkgs...)
	default:
		return append([]string{"npm", "install", "--save-dev"}, pkgs...)
	}
}

func pythonToolCommand(lookPath func(string) (string, error), pkg string) []string {
	if hasBinary(lookPath, "uv") {
		return []string{"uv", "tool", "install", pkg}
	}
	if hasBinary(lookPath, "pipx") {
		return []string{"pipx", "install", pkg}
	}
	if hasBinary(lookPath, "python3") {
		return []string{"python3", "-m", "pip", "install", "--user", pkg}
	}
	return nil
}

func hasBinary(lookPath func(string) (string, error), name string) bool {
	if lookPath == nil {
		return false
	}
	_, err := lookPath(name)
	return err == nil
}

func ensureBufReader(in io.Reader) *bufio.Reader {
	if reader, ok := in.(*bufio.Reader); ok {
		return reader
	}
	return bufio.NewReader(in)
}

func PromptInstallDeps(in io.Reader, out io.Writer, steps []DepStep) (bool, error) {
	if len(steps) == 0 {
		return false, nil
	}
	if in == nil {
		return false, errors.New("prompt input reader is nil")
	}
	if out == nil {
		out = io.Discard
	}
	fmt.Fprintln(out, "Missing linter dependencies:")
	for _, step := range steps {
		if step.ManualHint != "" {
			fmt.Fprintf(out, "  - %-16s %s\n", step.Label, step.ManualHint)
			continue
		}
		fmt.Fprintf(out, "  - %-16s %s\n", step.Label, formatDepCommand(step))
	}
	if !hasRunnableDep(steps) {
		return false, nil
	}
	fmt.Fprint(out, "Install missing linter dependencies now? [y/N]: ")
	reader := ensureBufReader(in)
	rawLine, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	answer := strings.ToLower(strings.TrimSpace(rawLine))
	return answer == "y" || answer == "yes", nil
}

func isManualDep(step DepStep) bool {
	return step.ManualHint != "" || len(step.Command) == 0
}

func hasRunnableDep(steps []DepStep) bool {
	for _, step := range steps {
		if !isManualDep(step) {
			return true
		}
	}
	return false
}

func InstallDeps(repoRoot string, steps []DepStep, dryRun bool, runCmd func(dir string, args []string) error) []DepResult {
	if runCmd == nil {
		runCmd = defaultRunCmd
	}
	realRoot, rootErr := resolveRoot(repoRoot)
	results := make([]DepResult, 0, len(steps))
	for _, step := range steps {
		if isManualDep(step) {
			results = append(results, DepResult{Step: step, Status: DepManual})
			continue
		}
		if dryRun {
			results = append(results, DepResult{Step: step, Status: DepPlanned})
			continue
		}
		if rootErr != nil {
			results = append(results, DepResult{Step: step, Status: DepFailed, Err: rootErr.Error()})
			continue
		}
		workDir, err := safeDepWorkDir(realRoot, step.Dir)
		if err != nil {
			results = append(results, DepResult{Step: step, Status: DepFailed, Err: err.Error()})
			continue
		}
		if err := runCmd(workDir, step.Command); err != nil {
			results = append(results, DepResult{Step: step, Status: DepFailed, Err: err.Error()})
			continue
		}
		results = append(results, DepResult{Step: step, Status: DepInstalled})
	}
	return results
}

func safeDepWorkDir(realRoot, rel string) (string, error) {
	if rel == "" || rel == "." {
		return realRoot, nil
	}
	target, err := safeTargetPath(realRoot, rel)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(target)
	if err != nil {
		return "", fmt.Errorf("resolve dep dir %s: %w", rel, err)
	}
	if !isContained(realRoot, resolved) {
		return "", fmt.Errorf("dep dir escapes repo root: %s", rel)
	}
	return resolved, nil
}

func runDeps(in io.Reader, info RepoInfo, selected []Option, opts Options) ([]DepResult, error) {
	steps := PlanDeps(info, selected, opts.LookPath)
	if len(steps) == 0 {
		return nil, nil
	}
	if opts.DryRun {
		if opts.InstallDeps || (opts.Interactive && !opts.Yes) {
			return InstallDeps(info.Root, steps, true, opts.RunCmd), nil
		}
		return markSkippedDeps(steps), nil
	}
	if opts.InstallDeps {
		return InstallDeps(info.Root, steps, false, opts.RunCmd), nil
	}
	if opts.Interactive && !opts.Yes {
		accepted, err := PromptInstallDeps(in, opts.Out, steps)
		if err != nil {
			return nil, err
		}
		if accepted {
			return InstallDeps(info.Root, steps, false, opts.RunCmd), nil
		}
	}
	return markSkippedDeps(steps), nil
}

func markSkippedDeps(steps []DepStep) []DepResult {
	results := make([]DepResult, 0, len(steps))
	for _, step := range steps {
		status := DepSkipped
		if isManualDep(step) {
			status = DepManual
		}
		results = append(results, DepResult{Step: step, Status: status})
	}
	return results
}

func RenderDeps(out io.Writer, deps []DepResult, dryRun bool) {
	if out == nil || len(deps) == 0 {
		return
	}
	color := render.UseColor(out)
	fmt.Fprintln(out, render.StyleANSI(color, "1", "Dependencies:"))
	prefix := ""
	if dryRun {
		prefix = "[dry-run] "
	}
	for _, dep := range deps {
		detail := formatDepCommand(dep.Step)
		if dep.Step.ManualHint != "" {
			detail = dep.Step.ManualHint
		}
		if dep.Err != "" {
			detail = fmt.Sprintf("%s (%s)", detail, dep.Err)
		}
		status := styleDepStatus(color, dep.Status)
		fmt.Fprintf(out, "  %s%s %s — %s\n", prefix, status, dep.Step.Label, detail)
	}
}

func styleDepStatus(color bool, status DepStatus) string {
	padded := fmt.Sprintf("%-9s", status)
	switch status {
	case DepInstalled:
		return render.StyleANSI(color, "32", padded)
	case DepFailed:
		return render.StyleANSI(color, "1;31", padded)
	case DepPlanned:
		return render.StyleANSI(color, "36", padded)
	case DepManual:
		return render.StyleANSI(color, "33", padded)
	default:
		return render.StyleANSI(color, "2", padded)
	}
}

func styleFileStatus(out io.Writer, status FileStatus) string {
	color := render.UseColor(out)
	padded := fmt.Sprintf("%-9s", status)
	switch status {
	case StatusCreate:
		return render.StyleANSI(color, "32", padded)
	case StatusOverwrite:
		return render.StyleANSI(color, "33", padded)
	default:
		return render.StyleANSI(color, "2", padded)
	}
}

func styleSetupHeader(out io.Writer, text string) string {
	return render.StyleANSI(render.UseColor(out), "1;36", text)
}

func formatDepCommand(step DepStep) string {
	cmd := strings.Join(step.Command, " ")
	if step.Dir != "" && step.Dir != "." {
		return fmt.Sprintf("(in %s) %s", step.Dir, cmd)
	}
	return cmd
}

func defaultRunCmd(dir string, args []string) error {
	if len(args) == 0 {
		return errors.New("empty command")
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	if err != nil {
		detail := strings.TrimSpace(string(output))
		if detail != "" {
			return fmt.Errorf("%s: %w: %s", strings.Join(args, " "), err, detail)
		}
		return fmt.Errorf("%s: %w", strings.Join(args, " "), err)
	}
	return nil
}
