package setup

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Options struct {
	Dir         string
	Version     string
	Yes         bool
	DryRun      bool
	Force       bool
	Only        []string
	Interactive bool
	InstallDeps bool
	LookPath    func(string) (string, error)
	RunCmd      func(dir string, args []string) error
	In          io.Reader
	Out         io.Writer
}

type FileStatus string

const (
	StatusCreate    FileStatus = "create"
	StatusUnchanged FileStatus = "unchanged"
	StatusSkip      FileStatus = "skip"
	StatusOverwrite FileStatus = "overwrite"
)

type FileResult struct {
	Path     string
	Status   FileStatus
	SourceID string
}

type Result struct {
	Info     RepoInfo
	Files    []FileResult
	Deps     []DepResult
	Canceled bool
	DryRun   bool
	Prompted bool
}

func Run(opts Options) (Result, error) {
	if opts.Dir == "" {
		opts.Dir = "."
	}
	if opts.In == nil {
		opts.In = os.Stdin
	}
	if opts.Out == nil {
		opts.Out = os.Stdout
	}
	info, err := Detect(opts.Dir)
	if err != nil {
		return Result{}, err
	}
	selected := Catalog(info)
	reader := ensureBufReader(opts.In)
	prompted := false
	if len(opts.Only) > 0 {
		selected, err = SelectByIDs(selected, opts.Only)
		if err != nil {
			return Result{}, err
		}
	} else if opts.Interactive && !opts.Yes {
		prompted = true
		var canceled bool
		selected, canceled, err = Prompt(reader, opts.Out, info, selected)
		if err != nil {
			return Result{}, err
		}
		if canceled {
			return Result{Info: info, Canceled: true, DryRun: opts.DryRun, Prompted: true}, nil
		}
	}
	plan := buildPlan(info, selected, opts.Version)
	files, err := Apply(info.Root, plan, opts.Force, opts.DryRun)
	if err != nil {
		return Result{}, err
	}
	deps, err := runDeps(reader, info, selected, opts)
	if err != nil {
		return Result{}, err
	}
	return Result{Info: info, Files: files, Deps: deps, DryRun: opts.DryRun, Prompted: prompted}, nil
}

func IsTerminal() bool {
	if os.Getenv("CI") != "" || os.Getenv("GITHUB_ACTIONS") != "" {
		return false
	}
	inInfo, err := os.Stdin.Stat()
	if err != nil || inInfo.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	outInfo, err := os.Stdout.Stat()
	if err != nil || outInfo.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	return true
}

func RenderSummary(out io.Writer, res Result) {
	if out == nil {
		return
	}
	if !res.Prompted {
		writeDetectedHeader(out, res.Info)
	}
	if res.Canceled {
		fmt.Fprintln(out, "Setup canceled. No files written.")
		return
	}
	if len(res.Files) == 0 {
		fmt.Fprintln(out, "No files planned (no supported tracked languages selected).")
		RenderDeps(out, res.Deps, res.DryRun)
		return
	}
	prefix := ""
	if res.DryRun {
		prefix = "[dry-run] "
	}
	for _, f := range res.Files {
		fmt.Fprintf(out, "  %s%s %s\n", prefix, styleFileStatus(out, f.Status), f.Path)
	}
	RenderDeps(out, res.Deps, res.DryRun)
}

func writeDetectedHeader(out io.Writer, info RepoInfo) {
	langs := detectedLabels(info)
	scope := info.TargetRel
	if scope == "" || scope == "." {
		scope = info.Root
	} else {
		scope = filepath.Join(info.Root, filepath.FromSlash(scope))
	}
	head := styleSetupHeader(out, "ratchet setup")
	if len(langs) == 0 {
		fmt.Fprintf(out, "%s — %s (%d tracked files, none matched)\n", head, scope, info.TrackedCount)
		return
	}
	fmt.Fprintf(out, "%s — %s (%d tracked files: %s)\n", head, scope, info.TrackedCount, strings.Join(langs, ", "))
}

func detectedLabels(info RepoInfo) []string {
	var labels []string
	if info.HasGo {
		labels = append(labels, "Go")
	}
	if info.HasTS {
		labels = append(labels, "TS/JS")
	}
	if info.HasPython {
		labels = append(labels, "Python")
	}
	if info.HasGDScript {
		labels = append(labels, "GDScript")
	}
	if info.HasCPP {
		labels = append(labels, "C/C++")
	}
	if info.HasWorkflows {
		labels = append(labels, "GH Actions")
	}
	return labels
}

func Prompt(in io.Reader, out io.Writer, info RepoInfo, opts []Option) ([]Option, bool, error) {
	if in == nil {
		return nil, false, errors.New("prompt input reader is nil")
	}
	if out == nil {
		out = io.Discard
	}
	current := make([]Option, len(opts))
	copy(current, opts)
	showAll := !info.HasAnyLangOrWorkflow()
	writeDetectedHeader(out, info)
	reader := ensureBufReader(in)
	for {
		writePromptMenu(out, info, current, showAll)
		rawLine, readErr := reader.ReadString('\n')
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return nil, false, readErr
		}
		if errors.Is(readErr, io.EOF) && rawLine == "" {
			return current, true, nil
		}
		line := strings.TrimSpace(rawLine)
		next, done, canceled, nextShowAll, feedback := handlePromptLine(line, info, current, showAll)
		current = next
		showAll = nextShowAll
		if feedback != "" {
			fmt.Fprintln(out, feedback)
		}
		if done {
			return current, canceled, nil
		}
	}
}

func handlePromptLine(line string, info RepoInfo, current []Option, showAll bool) ([]Option, bool, bool, bool, string) {
	switch strings.ToLower(line) {
	case "":
		return current, true, false, showAll, ""
	case "q", "quit":
		return current, true, true, showAll, ""
	case "a", "all":
		return Catalog(info), false, false, showAll, "Reset to defaults."
	case "n", "none":
		cleared := make([]Option, len(current))
		copy(cleared, current)
		for i := range cleared {
			cleared[i].Enabled = false
		}
		return cleared, false, false, showAll, "Cleared selection."
	case "m", "more":
		return current, false, false, !showAll, ""
	}
	next, err := toggleIndices(current, line)
	if err != nil {
		return current, false, false, showAll, err.Error()
	}
	return next, false, false, showAll, ""
}

func toggleIndices(current []Option, line string) ([]Option, error) {
	normalized := strings.ReplaceAll(line, ",", " ")
	fields := strings.Fields(normalized)
	if len(fields) == 0 {
		return current, errors.New("invalid input")
	}
	next := make([]Option, len(current))
	copy(next, current)
	for _, token := range fields {
		num, err := strconv.Atoi(token)
		if err != nil || num < 1 || num > len(next) {
			return current, fmt.Errorf("invalid selection %q (expected 1-%d)", token, len(next))
		}
		next, err = ToggleOption(next, num-1)
		if err != nil {
			return current, err
		}
	}
	return next, nil
}

func writePromptMenu(out io.Writer, info RepoInfo, opts []Option, showAll bool) {
	fmt.Fprintln(out, "Select setup items:")
	for i, opt := range opts {
		if !showAll && !opt.Detected && !opt.Enabled {
			continue
		}
		mark := " "
		if opt.Enabled {
			mark = "x"
		}
		hint := ""
		if opt.ExclusiveGroup != "" {
			hint = fmt.Sprintf(" [%s]", opt.ExclusiveGroup)
		}
		files := ""
		if len(opt.Files) > 0 {
			files = " -> " + strings.Join(opt.Files, ", ")
			if anyTargetExists(info.Root, opt.Files) {
				files += " (exists)"
			}
		} else if opt.Description != "" {
			files = " — " + opt.Description
		}
		fmt.Fprintf(out, "  %2d) [%s] %-15s%s%s\n", i+1, mark, opt.ID, hint, files)
	}
	fmt.Fprint(out, "Toggle (# or \"5 7\"), [a] defaults, [m] undetected, [n] none, [Enter] apply, [q] cancel: ")
}

func anyTargetExists(root string, rels []string) bool {
	for _, rel := range rels {
		if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rel))); err == nil {
			return true
		}
	}
	return false
}

func Apply(repoRoot string, files []PlannedFile, force, dryRun bool) ([]FileResult, error) {
	realRoot, err := resolveRoot(repoRoot)
	if err != nil {
		return nil, err
	}
	results := make([]FileResult, 0, len(files))
	for _, file := range files {
		res, err := applySingleFile(realRoot, file, force, dryRun)
		if err != nil {
			return nil, err
		}
		results = append(results, res)
	}
	return results, nil
}

func applySingleFile(realRoot string, file PlannedFile, force, dryRun bool) (FileResult, error) {
	target, err := safeTargetPath(realRoot, file.Path)
	if err != nil {
		return FileResult{}, err
	}
	existing, statErr := os.Lstat(target)
	if statErr == nil {
		return applyExistingFile(target, existing, file, force, dryRun)
	}
	if !errors.Is(statErr, os.ErrNotExist) {
		return FileResult{}, fmt.Errorf("stat %s: %w", file.Path, statErr)
	}
	if !dryRun {
		if err := writePlannedFile(target, file, true); err != nil {
			return FileResult{}, err
		}
	}
	return FileResult{Path: file.Path, Status: StatusCreate, SourceID: file.SourceID}, nil
}

func applyExistingFile(target string, info os.FileInfo, file PlannedFile, force, dryRun bool) (FileResult, error) {
	if info.Mode()&os.ModeSymlink != 0 {
		return FileResult{}, fmt.Errorf("refusing to write symlink %s", file.Path)
	}
	if info.IsDir() {
		return FileResult{}, fmt.Errorf("target path is a directory: %s", file.Path)
	}
	current, err := os.ReadFile(target)
	if err != nil {
		return FileResult{}, fmt.Errorf("read %s: %w", file.Path, err)
	}
	if bytes.Equal(current, []byte(file.Content)) {
		return FileResult{Path: file.Path, Status: StatusUnchanged, SourceID: file.SourceID}, nil
	}
	if !force {
		return FileResult{Path: file.Path, Status: StatusSkip, SourceID: file.SourceID}, nil
	}
	if !dryRun {
		if err := writePlannedFile(target, file, false); err != nil {
			return FileResult{}, err
		}
	}
	return FileResult{Path: file.Path, Status: StatusOverwrite, SourceID: file.SourceID}, nil
}

func writePlannedFile(target string, file PlannedFile, createDir bool) error {
	if createDir {
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("mkdir %s: %w", filepath.Dir(file.Path), err)
		}
	}
	if err := os.WriteFile(target, []byte(file.Content), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", file.Path, err)
	}
	return nil
}

func resolveRoot(repoRoot string) (string, error) {
	absRoot, err := filepath.Abs(repoRoot)
	if err != nil {
		return "", fmt.Errorf("abs root: %w", err)
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", fmt.Errorf("resolve root: %w", err)
	}
	return filepath.Clean(realRoot), nil
}

func safeTargetPath(realRoot, rel string) (string, error) {
	if strings.TrimSpace(rel) == "" {
		return "", errors.New("empty target path")
	}
	cleaned := filepath.Clean(filepath.FromSlash(rel))
	if filepath.IsAbs(cleaned) || cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path escapes repo root: %s", rel)
	}
	target := filepath.Join(realRoot, cleaned)
	if !isContained(realRoot, target) {
		return "", fmt.Errorf("path escapes repo root: %s", rel)
	}
	if err := ensureParentContained(realRoot, filepath.Dir(target), rel); err != nil {
		return "", err
	}
	return target, nil
}

func ensureParentContained(realRoot, dir, original string) error {
	probe := dir
	for {
		_, err := os.Lstat(probe)
		if err == nil {
			resolved, evalErr := filepath.EvalSymlinks(probe)
			if evalErr != nil {
				return fmt.Errorf("resolve parent %s: %w", original, evalErr)
			}
			if !isContained(realRoot, resolved) {
				return fmt.Errorf("parent escapes repo root: %s", original)
			}
			return nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("stat parent %s: %w", original, err)
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			return nil
		}
		probe = parent
	}
}

func isContained(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return false
	}
	return true
}
