package setup

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/veleno-dev/ratchet/internal/config"
	"go.yaml.in/yaml/v3"
)

func initTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runGitCmd(t, dir, "init", "-b", "main")
	runGitCmd(t, dir, "config", "user.name", "Test")
	runGitCmd(t, dir, "config", "user.email", "test@example.com")
	return dir
}

func writeTestFile(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", rel, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
}

func runGitCmd(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}

func commitAll(t *testing.T, dir string) {
	t.Helper()
	runGitCmd(t, dir, "add", "-A")
	runGitCmd(t, dir, "commit", "-m", "init")
}

func TestDetect_NonGitError(t *testing.T) {
	dir := t.TempDir()
	if _, err := Detect(dir); err == nil {
		t.Fatal("expected error for non-git directory")
	}
}

func TestDetect_IgnoresUntrackedFiles(t *testing.T) {
	dir := initTestRepo(t)
	writeTestFile(t, dir, "README.md", "hello\n")
	commitAll(t, dir)

	writeTestFile(t, dir, "main.go", "package main\nfunc main() {}\n")
	writeTestFile(t, dir, "app.py", "print('hi')\n")
	writeTestFile(t, dir, "web/package.json", `{"dependencies":{"react":"19.0.0"}}`)

	info, err := Detect(dir)
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}
	if info.HasGo || info.HasPython || info.HasTS || info.HasAnyLangOrWorkflow() {
		t.Fatalf("expected untracked files ignored, got %+v", info)
	}
	for _, opt := range Catalog(info) {
		if opt.Enabled {
			t.Fatalf("expected option %s disabled for empty repo", opt.ID)
		}
	}
}

func TestDetect_MultiLangTracked(t *testing.T) {
	dir := initTestRepo(t)
	writeTestFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.24\n")
	writeTestFile(t, dir, "cmd/app/main.go", "package main\nfunc main() {}\n")
	writeTestFile(t, dir, "vendor/skip.py", "x = 1\n")
	writeTestFile(t, dir, "web/package.json", `{"dependencies":{"solid-js":"1.9.0","typescript":"5.7.0"}}`)
	writeTestFile(t, dir, "web/bun.lock", "")
	writeTestFile(t, dir, "web/src/App.tsx", "export function App() { return <div/>; }\n")
	writeTestFile(t, dir, "scripts/pyproject.toml", "[project]\nname='s'\n")
	writeTestFile(t, dir, "scripts/run.py", "print(1)\n")
	writeTestFile(t, dir, "game/project.godot", "[application]\n")
	writeTestFile(t, dir, "game/player.gd", "extends Node\n")
	writeTestFile(t, dir, "native/foo.cpp", "int main() { return 0; }\n")
	writeTestFile(t, dir, ".github/workflows/ci.yml", "name: CI\n")
	commitAll(t, dir)

	info, err := Detect(dir)
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}
	if !info.HasGo || info.GoModDir != "." {
		t.Fatalf("bad go detection: %+v", info)
	}
	if !info.HasTS || !info.HasJSXOrTSX || len(info.TSProjects) != 1 {
		t.Fatalf("bad ts detection: %+v", info)
	}
	proj := info.TSProjects[0]
	if proj.Dir != "web" || proj.Manager != "bun" || !proj.HasLockfile || !proj.HasSolid || !proj.HasTS {
		t.Fatalf("bad ts project: %+v", proj)
	}
	if !info.HasPython || info.PyProjectDir != "scripts" {
		t.Fatalf("bad python detection: %+v", info)
	}
	if !info.HasGDScript || info.GDProjectDir != "game" {
		t.Fatalf("bad gdscript detection: %+v", info)
	}
	if !info.HasCPP || !info.HasWorkflows {
		t.Fatalf("bad cpp/workflow detection: %+v", info)
	}
}

func TestRun_SubdirScopedToTrackedFiles(t *testing.T) {
	dir := initTestRepo(t)
	writeTestFile(t, dir, "main.go", "package main\nfunc main() {}\n")
	writeTestFile(t, dir, "web/package.json", `{"dependencies":{"solid-js":"1.9.0"}}`)
	writeTestFile(t, dir, "web/src/App.jsx", "export function App() { return <div/>; }\n")
	commitAll(t, dir)

	res, err := Run(Options{Dir: filepath.Join(dir, "web"), Version: "0.11.0", Yes: true})
	if err != nil {
		t.Fatalf("subdir Run: %v", err)
	}
	if res.Info.HasGo || !res.Info.HasTS || res.Info.TargetRel != "web" {
		t.Fatalf("expected subdir scoped to web TS only, got %+v", res.Info)
	}
	paths := statusByPath(res.Files)
	for _, want := range []string{"web/ratchet.yaml", "web/eslint.config.js", ".github/workflows/ratchet.yml", ".github/workflows/lint.yml"} {
		if paths[want] != StatusCreate {
			t.Fatalf("expected %s created, got %+v", want, paths)
		}
	}
	wf, err := os.ReadFile(filepath.Join(dir, ".github/workflows/ratchet.yml"))
	if err != nil {
		t.Fatalf("read ratchet.yml: %v", err)
	}
	if !strings.Contains(string(wf), "veleno-dev/ratchet@v0.11.0") || !strings.Contains(string(wf), "dir: web") {
		t.Fatalf("unexpected ratchet.yml:\n%s", string(wf))
	}
	eslint, err := os.ReadFile(filepath.Join(dir, "web/eslint.config.js"))
	if err != nil {
		t.Fatalf("read eslint.config.js: %v", err)
	}
	if !strings.Contains(string(eslint), "eslint-plugin-solid/configs/recommended") {
		t.Fatalf("expected non-TS solid config, got:\n%s", string(eslint))
	}
}

func TestRun_IdempotencyAndForce(t *testing.T) {
	dir := initTestRepo(t)
	writeTestFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.24\n")
	writeTestFile(t, dir, "cmd/app/main.go", "package main\nfunc main() {}\n")
	commitAll(t, dir)

	res1, err := Run(Options{Dir: dir, Yes: true})
	if err != nil {
		t.Fatalf("first Run: %v", err)
	}
	assertAllStatus(t, res1.Files, StatusCreate)

	res2, err := Run(Options{Dir: dir, Yes: true})
	if err != nil {
		t.Fatalf("second Run: %v", err)
	}
	assertAllStatus(t, res2.Files, StatusUnchanged)

	writeTestFile(t, dir, "ratchet.yaml", "version: 1\ncaps:\n  file_loc: 500\n")
	res3, err := Run(Options{Dir: dir, Yes: true})
	if err != nil {
		t.Fatalf("third Run: %v", err)
	}
	if statusByPath(res3.Files)["ratchet.yaml"] != StatusSkip {
		t.Fatalf("expected custom ratchet.yaml skipped, got %+v", res3.Files)
	}

	res4, err := Run(Options{Dir: dir, Yes: true, Force: true})
	if err != nil {
		t.Fatalf("fourth Run: %v", err)
	}
	if statusByPath(res4.Files)["ratchet.yaml"] != StatusOverwrite {
		t.Fatalf("expected custom ratchet.yaml overwritten, got %+v", res4.Files)
	}
}

func TestRun_DryRunAndOnly(t *testing.T) {
	dir := initTestRepo(t)
	writeTestFile(t, dir, "go.mod", "module example.com/app\n\ngo 1.24\n")
	commitAll(t, dir)

	res, err := Run(Options{Dir: dir, Yes: true, DryRun: true, Only: []string{"go-vet", "ratchet"}})
	if err != nil {
		t.Fatalf("dry Run: %v", err)
	}
	paths := statusByPath(res.Files)
	if paths["ratchet.yaml"] != StatusCreate || paths[".github/workflows/lint.yml"] != StatusCreate {
		t.Fatalf("expected ratchet.yaml + auto-enabled lint.yml, got %+v", paths)
	}
	for _, f := range res.Files {
		if _, err := os.Stat(filepath.Join(dir, f.Path)); !os.IsNotExist(err) {
			t.Fatalf("dry-run must not write %s", f.Path)
		}
	}
	var summary bytes.Buffer
	RenderSummary(&summary, res)
	if !strings.Contains(summary.String(), "[dry-run]") {
		t.Fatalf("expected [dry-run] in summary, got:\n%s", summary.String())
	}
	if _, err := Run(Options{Dir: dir, Yes: true, Only: []string{"no-such-option"}}); err == nil {
		t.Fatal("expected error for unknown --only option")
	}
}

func TestApply_RejectsPathEscapeAndSymlink(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	writeTestFile(t, outside, "secret.json", `{"dependencies":{"react":"19.0.0"}}`)
	if err := os.Symlink(filepath.Join(outside, "secret.json"), filepath.Join(dir, "package.json")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if _, err := Apply(dir, []PlannedFile{{Path: "../escape.yaml", Content: "x: 1\n"}}, false, false); err == nil {
		t.Fatal("expected path escape error")
	}
	if _, err := readContainedFile(dir, "package.json"); err == nil {
		t.Fatal("expected symlink escape error")
	}
}

func TestPrompt_ToggleGroupAndCancel(t *testing.T) {
	info := RepoInfo{
		Root:  "/tmp/repo",
		HasTS: true,
		TSProjects: []TSProject{
			{Dir: ".", Manager: "npm", HasTS: true},
		},
	}
	opts := Catalog(info)

	var out bytes.Buffer
	selected, canceled, err := Prompt(strings.NewReader("7\n\n"), &out, info, opts)
	if err != nil || canceled {
		t.Fatalf("Prompt toggle: canceled=%v err=%v", canceled, err)
	}
	byID := enabledByID(selected)
	if byID["ts-eslint"] || !byID["ts-oxlint"] {
		t.Fatalf("expected ts-oxlint to replace ts-eslint, got %+v", byID)
	}

	out.Reset()
	selected, canceled, err = Prompt(strings.NewReader("m\n5 8\n\n"), &out, info, opts)
	if err != nil || canceled {
		t.Fatalf("Prompt multi: canceled=%v err=%v", canceled, err)
	}
	byID = enabledByID(selected)
	if !byID["golangci-lint"] || !byID["ts-biome"] || byID["ts-eslint"] {
		t.Fatalf("expected golangci-lint and ts-biome enabled, got %+v", byID)
	}

	out.Reset()
	selected, canceled, err = Prompt(strings.NewReader("n\n4\n\n"), &out, info, opts)
	if err != nil || canceled {
		t.Fatalf("Prompt ci-only: canceled=%v err=%v", canceled, err)
	}
	byID = enabledByID(selected)
	if !byID["go-vet"] || !byID["lint-ci"] {
		t.Fatalf("expected toggling go-vet to auto-enable lint-ci, got %+v", byID)
	}

	out.Reset()
	_, canceled, err = Prompt(strings.NewReader("q\n"), &out, info, opts)
	if err != nil || !canceled {
		t.Fatalf("expected cancel, got canceled=%v err=%v", canceled, err)
	}
}

func TestLintWorkflow_PackageManagerEdgeCases(t *testing.T) {
	dir := initTestRepo(t)
	writeTestFile(t, dir, "package-lock.json", "{}")
	writeTestFile(t, dir, "web/package.json", `{"dependencies":{"typescript":"5.7.0"}}`)
	commitAll(t, dir)

	info, err := Detect(dir)
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}
	wf := renderLintWorkflow(info, map[string]bool{"ts-eslint": true})
	if strings.Contains(wf, "npm ci") || !strings.Contains(wf, "npm install") {
		t.Fatalf("subdir without local lockfile must use npm install, got:\n%s", wf)
	}

	rootPnpm := initTestRepo(t)
	writeTestFile(t, rootPnpm, "package.json", `{"packageManager":"pnpm@10.0.0"}`)
	writeTestFile(t, rootPnpm, "pnpm-lock.yaml", "")
	commitAll(t, rootPnpm)

	pnpmInfo, err := Detect(rootPnpm)
	if err != nil {
		t.Fatalf("Detect pnpm: %v", err)
	}
	pnpmWF := renderLintWorkflow(pnpmInfo, map[string]bool{"ts-eslint": true})
	if strings.Contains(pnpmWF, "version: 9") || !strings.Contains(pnpmWF, "pnpm install --frozen-lockfile") {
		t.Fatalf("root pnpm with packageManager must omit version: 9, got:\n%s", pnpmWF)
	}
}

func TestPlan_ValidGeneratedFiles(t *testing.T) {
	dir := initTestRepo(t)
	info := RepoInfo{
		Root:          dir,
		DefaultBranch: "main",
		HasGo:         true,
		GoModDir:      ".",
		HasTS:         true,
		HasTSCode:     true,
		HasJSXOrTSX:   true,
		TSProjects: []TSProject{
			{Dir: "web", Manager: "pnpm", HasLockfile: true, HasSolid: true, HasTS: true},
		},
		HasPython:    true,
		HasGDScript:  true,
		HasCPP:       true,
		HasWorkflows: true,
	}
	allIDs := []string{
		"ratchet", "ratchet-ci", "lint-ci", "go-vet", "golangci-lint",
		"ts-eslint", "py-ruff", "gd-gdlint", "cpp-clang-tidy", "gh-actionlint",
	}
	opts, err := SelectByIDs(Catalog(info), allIDs)
	if err != nil {
		t.Fatalf("SelectByIDs: %v", err)
	}
	plan := Plan(info, opts)
	if _, err := Apply(dir, plan, true, false); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if _, err := config.Load(dir, ""); err != nil {
		t.Fatalf("config.Load failed on generated ratchet.yaml: %v", err)
	}
	for _, f := range plan {
		switch filepath.Ext(f.Path) {
		case ".yaml", ".yml":
			var doc any
			if err := yaml.Unmarshal([]byte(f.Content), &doc); err != nil {
				t.Fatalf("invalid YAML in %s: %v", f.Path, err)
			}
		case ".json":
			var doc any
			if err := json.Unmarshal([]byte(f.Content), &doc); err != nil {
				t.Fatalf("invalid JSON in %s: %v", f.Path, err)
			}
		}
	}
	for _, extra := range []string{"ts-oxlint", "ts-biome"} {
		altOpts, err := SelectByIDs(Catalog(info), []string{extra})
		if err != nil {
			t.Fatalf("SelectByIDs(%s): %v", extra, err)
		}
		files := Plan(info, altOpts)
		if len(files) != 1 || !strings.HasPrefix(files[0].Path, "web/") {
			t.Fatalf("expected %s under web/, got %+v", extra, files)
		}
		var doc any
		if err := json.Unmarshal([]byte(files[0].Content), &doc); err != nil {
			t.Fatalf("invalid JSON in %s: %v", files[0].Path, err)
		}
	}
}

func assertAllStatus(t *testing.T, results []FileResult, want FileStatus) {
	t.Helper()
	for _, r := range results {
		if r.Status != want {
			t.Fatalf("expected %s to have status %s, got %s", r.Path, want, r.Status)
		}
	}
}

func statusByPath(results []FileResult) map[string]FileStatus {
	out := make(map[string]FileStatus, len(results))
	for _, r := range results {
		out[r.Path] = r.Status
	}
	return out
}

func enabledByID(opts []Option) map[string]bool {
	out := make(map[string]bool, len(opts))
	for _, opt := range opts {
		out[opt.ID] = opt.Enabled
	}
	return out
}
