package setup

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/veleno-dev/ratchet/internal/model"
	"github.com/veleno-dev/ratchet/internal/source"
)

type TSProject struct {
	Dir             string
	Manager         string
	HasLockfile     bool
	DeclaredManager bool
	HasSolid        bool
	HasReact        bool
	HasTS           bool
}

type RepoInfo struct {
	Root          string
	TargetDir     string
	TargetRel     string
	DefaultBranch string
	HasGo         bool
	GoModDir      string
	HasTS         bool
	HasTSCode     bool
	HasJSXOrTSX   bool
	TSProjects    []TSProject
	HasPython     bool
	PyProjectDir  string
	HasGDScript   bool
	GDProjectDir  string
	HasCPP        bool
	HasWorkflows  bool
	TrackedCount  int
}

func (info RepoInfo) HasAnyLangOrWorkflow() bool {
	return info.HasGo || info.HasTS || info.HasPython || info.HasGDScript || info.HasCPP || info.HasWorkflows
}

var ignoredSegments = map[string]bool{
	"vendor":       true,
	"node_modules": true,
	".worktrees":   true,
	"dist":         true,
	"build":        true,
	"testdata":     true,
}

func Detect(dir string) (RepoInfo, error) {
	if strings.TrimSpace(dir) == "" {
		dir = "."
	}
	root, targetDir, targetRel, err := resolveGitTarget(dir)
	if err != nil {
		return RepoInfo{}, err
	}
	files, err := listTrackedFiles(targetDir)
	if err != nil {
		return RepoInfo{}, err
	}
	info := RepoInfo{
		Root:          root,
		TargetDir:     targetDir,
		TargetRel:     targetRel,
		DefaultBranch: detectDefaultBranch(root),
		TrackedCount:  len(files),
	}
	scanTrackedFiles(&info, files)
	return info, nil
}

func resolveGitTarget(dir string) (string, string, string, error) {
	absTarget, err := filepath.Abs(dir)
	if err != nil {
		return "", "", "", fmt.Errorf("resolve target dir: %w", err)
	}
	inside, err := runGit(absTarget, "rev-parse", "--is-inside-work-tree")
	if err != nil || strings.TrimSpace(inside) != "true" {
		return "", "", "", fmt.Errorf("setup requires a git repository: %s is not inside a git worktree", dir)
	}
	rootOut, err := runGit(absTarget, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", "", "", fmt.Errorf("resolve git root: %w", err)
	}
	root, err := resolveRoot(strings.TrimSpace(rootOut))
	if err != nil {
		return "", "", "", err
	}
	targetDir, err := resolveRoot(absTarget)
	if err != nil {
		return "", "", "", err
	}
	targetRel, err := filepath.Rel(root, targetDir)
	if err != nil {
		return "", "", "", fmt.Errorf("resolve target relative path: %w", err)
	}
	return root, targetDir, filepath.ToSlash(filepath.Clean(targetRel)), nil
}

func scanTrackedFiles(info *RepoInfo, files []string) {
	state := newScanState()
	for _, rel := range files {
		if isWorkflowFile(rel) {
			info.HasWorkflows = true
		}
		if hasIgnoredSegment(rel) {
			continue
		}
		state.recordFile(info, rel)
	}
	finalizeScan(info, state)
}

type scanState struct {
	goModDirs  []string
	pyProjDirs []string
	gdProjDirs []string
	pkgJSONs   []string
	tsDirs     map[string]bool
	lockfiles  map[string]string
}

func newScanState() *scanState {
	return &scanState{
		tsDirs:    make(map[string]bool),
		lockfiles: make(map[string]string),
	}
}

func (state *scanState) recordFile(info *RepoInfo, rel string) {
	base := path.Base(rel)
	dir := path.Dir(rel)
	state.recordManifest(info, base, dir, rel)
	lang, ok := source.DetectLang(rel)
	if !ok {
		return
	}
	switch lang {
	case model.LangGo:
		info.HasGo = true
	case model.LangTS:
		info.HasTS = true
		state.recordTSExtension(info, dir, strings.ToLower(base))
	case model.LangPy:
		info.HasPython = true
	case model.LangGD:
		info.HasGDScript = true
	case model.LangCPP:
		info.HasCPP = true
	}
}

func (state *scanState) recordManifest(info *RepoInfo, base, dir, rel string) {
	switch base {
	case "go.mod":
		info.HasGo = true
		state.goModDirs = append(state.goModDirs, dir)
	case "package.json":
		state.pkgJSONs = append(state.pkgJSONs, rel)
	case "pyproject.toml":
		info.HasPython = true
		state.pyProjDirs = append(state.pyProjDirs, dir)
	case "project.godot":
		info.HasGDScript = true
		state.gdProjDirs = append(state.gdProjDirs, dir)
	case "bun.lock", "bun.lockb":
		state.lockfiles[dir] = "bun"
	case "pnpm-lock.yaml":
		state.lockfiles[dir] = "pnpm"
	case "yarn.lock":
		state.lockfiles[dir] = "yarn"
	case "package-lock.json":
		state.lockfiles[dir] = "npm"
	}
}

func (state *scanState) recordTSExtension(info *RepoInfo, dir, base string) {
	switch {
	case strings.HasSuffix(base, ".tsx"):
		state.tsDirs[dir] = true
		info.HasTSCode = true
		info.HasJSXOrTSX = true
	case strings.HasSuffix(base, ".ts"), strings.HasSuffix(base, ".mts"), strings.HasSuffix(base, ".cts"):
		state.tsDirs[dir] = true
		info.HasTSCode = true
	case strings.HasSuffix(base, ".jsx"):
		info.HasJSXOrTSX = true
	}
}

func finalizeScan(info *RepoInfo, state *scanState) {
	baseDir := info.TargetDir
	if baseDir == "" {
		baseDir = info.Root
	}
	if len(state.goModDirs) > 0 {
		info.GoModDir = shallowestDir(state.goModDirs)
	}
	if len(state.pyProjDirs) > 0 {
		info.PyProjectDir = shallowestDir(state.pyProjDirs)
	}
	if len(state.gdProjDirs) > 0 {
		info.GDProjectDir = shallowestDir(state.gdProjDirs)
	}
	sort.Strings(state.pkgJSONs)
	for _, pkgPath := range state.pkgJSONs {
		proj := buildTSProject(baseDir, pkgPath, state)
		info.TSProjects = append(info.TSProjects, proj)
		info.HasTS = true
	}
}

type packageJSON struct {
	PackageManager  string            `json:"packageManager"`
	Dependencies    map[string]string `json:"dependencies"`
	DevDependencies map[string]string `json:"devDependencies"`
}

func buildTSProject(baseDir, pkgPath string, state *scanState) TSProject {
	dir := path.Dir(pkgPath)
	mgr, hasLock, declared := detectPackageManager(dir, "", state.lockfiles)
	proj := TSProject{Dir: dir, Manager: mgr, HasLockfile: hasLock, DeclaredManager: declared}
	if data, err := readContainedFile(baseDir, pkgPath); err == nil {
		var pkg packageJSON
		if json.Unmarshal(data, &pkg) == nil {
			proj.HasSolid = hasDep(pkg, "solid-js")
			proj.HasReact = hasDep(pkg, "react")
			proj.HasTS = hasDep(pkg, "typescript")
			proj.Manager, proj.HasLockfile, proj.DeclaredManager = detectPackageManager(dir, pkg.PackageManager, state.lockfiles)
		}
	}
	for fileDir := range state.tsDirs {
		if isWithinDir(fileDir, dir) {
			proj.HasTS = true
		}
	}
	return proj
}

func hasDep(pkg packageJSON, name string) bool {
	if _, ok := pkg.Dependencies[name]; ok {
		return true
	}
	_, ok := pkg.DevDependencies[name]
	return ok
}

func detectPackageManager(dir, declared string, lockfiles map[string]string) (string, bool, bool) {
	dirLock, hasDirLock := lockfiles[dir]
	lower := strings.ToLower(strings.TrimSpace(declared))
	for _, name := range []string{"bun", "pnpm", "yarn", "npm"} {
		if strings.HasPrefix(lower, name+"@") || lower == name {
			return name, hasDirLock && dirLock == name, true
		}
	}
	if hasDirLock {
		return dirLock, true, false
	}
	if mgr, ok := lockfiles["."]; ok {
		return mgr, dir == ".", false
	}
	return "npm", false, false
}

func readContainedFile(baseDir, rel string) ([]byte, error) {
	realBase, err := resolveRoot(baseDir)
	if err != nil {
		return nil, err
	}
	target, err := safeTargetPath(realBase, rel)
	if err != nil {
		return nil, err
	}
	resolved, err := filepath.EvalSymlinks(target)
	if err != nil {
		return nil, err
	}
	if !isContained(realBase, resolved) {
		return nil, fmt.Errorf("symlink escapes repo root: %s", rel)
	}
	return os.ReadFile(resolved)
}

func listTrackedFiles(root string) ([]string, error) {
	cmd := exec.Command("git", "-C", root, "ls-files", "-z")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git ls-files: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	raw := bytes.Split(stdout.Bytes(), []byte{0})
	files := make([]string, 0, len(raw))
	for _, entry := range raw {
		if len(entry) == 0 {
			continue
		}
		files = append(files, filepath.ToSlash(string(entry)))
	}
	return files, nil
}

func detectDefaultBranch(root string) string {
	if out, err := runGit(root, "symbolic-ref", "--short", "refs/remotes/origin/HEAD"); err == nil {
		if branch := strings.TrimPrefix(strings.TrimSpace(out), "origin/"); branch != "" {
			return branch
		}
	}
	for _, candidate := range []string{"main", "master"} {
		if _, err := runGit(root, "rev-parse", "--verify", "--quiet", "refs/heads/"+candidate); err == nil {
			return candidate
		}
	}
	if cur, err := runGit(root, "branch", "--show-current"); err == nil {
		if branch := strings.TrimSpace(cur); branch != "" {
			return branch
		}
	}
	return "main"
}

func runGit(dir string, args ...string) (string, error) {
	fullArgs := append([]string{"-C", dir}, args...)
	cmd := exec.Command("git", fullArgs...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return stdout.String(), nil
}

func hasIgnoredSegment(rel string) bool {
	parts := strings.Split(rel, "/")
	for _, seg := range parts[:len(parts)-1] {
		if ignoredSegments[seg] {
			return true
		}
	}
	return false
}

func isWorkflowFile(rel string) bool {
	if !strings.HasPrefix(rel, ".github/workflows/") {
		return false
	}
	lower := strings.ToLower(rel)
	return strings.HasSuffix(lower, ".yml") || strings.HasSuffix(lower, ".yaml")
}

func isWithinDir(fileDir, targetDir string) bool {
	if targetDir == "." {
		return true
	}
	return fileDir == targetDir || strings.HasPrefix(fileDir, targetDir+"/")
}

func shallowestDir(dirs []string) string {
	sort.Slice(dirs, func(i, j int) bool {
		di, dj := dirDepth(dirs[i]), dirDepth(dirs[j])
		if di != dj {
			return di < dj
		}
		return dirs[i] < dirs[j]
	})
	return dirs[0]
}

func dirDepth(dir string) int {
	if dir == "." {
		return 0
	}
	return strings.Count(dir, "/") + 1
}
