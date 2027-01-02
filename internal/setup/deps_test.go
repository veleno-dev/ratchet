package setup

import (
	"bytes"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type recordedCmd struct {
	dir  string
	args []string
}

func fakeLookPath(present ...string) func(string) (string, error) {
	set := make(map[string]bool, len(present))
	for _, name := range present {
		set[name] = true
	}
	return func(name string) (string, error) {
		if set[name] {
			return "/usr/bin/" + name, nil
		}
		return "", errors.New("not found")
	}
}

func TestPlanDeps_TSMissingOnly(t *testing.T) {
	cases := []struct {
		name     string
		optionID string
		pkgJSON  string
		manager  string
		hasTS    bool
		hasSolid bool
		hasReact bool
		wantCmd  []string
	}{
		{
			name:     "eslint bun skips existing",
			optionID: "ts-eslint",
			pkgJSON:  `{"dependencies":{"solid-js":"1.9.0"},"devDependencies":{"eslint":"9.0.0","typescript-eslint":"8.0.0"}}`,
			manager:  "bun",
			hasTS:    true,
			hasSolid: true,
			wantCmd:  []string{"bun", "add", "-d", "@eslint/js", "eslint-plugin-solid"},
		},
		{
			name:     "eslint pnpm react",
			optionID: "ts-eslint",
			pkgJSON:  `{"dependencies":{"react":"19.0.0"}}`,
			manager:  "pnpm",
			hasReact: true,
			wantCmd:  []string{"pnpm", "add", "-D", "eslint", "@eslint/js", "eslint-plugin-react-hooks"},
		},
		{
			name:     "eslint yarn all present",
			optionID: "ts-eslint",
			pkgJSON:  `{"devDependencies":{"eslint":"9.0.0","@eslint/js":"9.0.0"}}`,
			manager:  "yarn",
			wantCmd:  nil,
		},
		{
			name:     "oxlint npm missing",
			optionID: "ts-oxlint",
			pkgJSON:  `{}`,
			manager:  "npm",
			wantCmd:  []string{"npm", "install", "--save-dev", "oxlint"},
		},
		{
			name:     "oxlint present skipped",
			optionID: "ts-oxlint",
			pkgJSON:  `{"devDependencies":{"oxlint":"0.15.0"}}`,
			manager:  "npm",
			wantCmd:  nil,
		},
		{
			name:     "biome yarn missing",
			optionID: "ts-biome",
			pkgJSON:  `{}`,
			manager:  "yarn",
			wantCmd:  []string{"yarn", "add", "-D", "@biomejs/biome"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := initTestRepo(t)
			writeTestFile(t, root, "web/package.json", tc.pkgJSON)
			commitAll(t, root)
			info := RepoInfo{
				Root:      root,
				TargetDir: root,
				TSProjects: []TSProject{{
					Dir:      "web",
					Manager:  tc.manager,
					HasTS:    tc.hasTS,
					HasSolid: tc.hasSolid,
					HasReact: tc.hasReact,
				}},
			}
			opts := []Option{{ID: tc.optionID, Enabled: true}}
			steps := PlanDeps(info, opts, fakeLookPath("bun", "pnpm", "yarn", "npm"))
			if len(tc.wantCmd) == 0 {
				if len(steps) != 0 {
					t.Fatalf("expected no steps, got %+v", steps)
				}
				return
			}
			if len(steps) != 1 {
				t.Fatalf("expected 1 step, got %+v", steps)
			}
			if steps[0].Dir != "web" {
				t.Fatalf("expected dir web, got %q", steps[0].Dir)
			}
			if !reflect.DeepEqual(steps[0].Command, tc.wantCmd) {
				t.Fatalf("got cmd %v, want %v", steps[0].Command, tc.wantCmd)
			}
		})
	}
}

func TestPlanDeps_SkipsMissingPackageJSON(t *testing.T) {
	root := initTestRepo(t)
	writeTestFile(t, root, "README.md", "hello\n")
	commitAll(t, root)
	info := RepoInfo{
		Root:       root,
		TargetDir:  root,
		TSProjects: []TSProject{{Dir: "web", Manager: "npm"}},
	}
	opts := []Option{{ID: "ts-eslint", Enabled: true}}
	if steps := PlanDeps(info, opts, fakeLookPath()); len(steps) != 0 {
		t.Fatalf("expected no steps without package.json, got %+v", steps)
	}
}

func TestPlanDeps_BinaryLookPath(t *testing.T) {
	info := RepoInfo{Root: t.TempDir()}
	opts := []Option{
		{ID: "golangci-lint", Enabled: true},
		{ID: "py-ruff", Enabled: true},
		{ID: "gd-gdlint", Enabled: true},
		{ID: "gh-actionlint", Enabled: true},
		{ID: "cpp-clang-tidy", Enabled: true},
	}

	steps := PlanDeps(info, opts, fakeLookPath("golangci-lint", "ruff", "gdlint", "actionlint", "clang-tidy"))
	if len(steps) != 0 {
		t.Fatalf("expected all binaries skipped, got %+v", steps)
	}

	missing := PlanDeps(info, opts, fakeLookPath("go", "python3"))
	if len(missing) != 5 {
		t.Fatalf("expected 5 missing steps, got %+v", missing)
	}
	if !reflect.DeepEqual(missing[0].Command, []string{"go", "install", "github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest"}) {
		t.Fatalf("unexpected golangci-lint cmd: %v", missing[0].Command)
	}
	if !reflect.DeepEqual(missing[1].Command, []string{"python3", "-m", "pip", "install", "--user", "ruff"}) {
		t.Fatalf("unexpected ruff cmd: %v", missing[1].Command)
	}
	if !reflect.DeepEqual(missing[2].Command, []string{"python3", "-m", "pip", "install", "--user", "gdtoolkit"}) {
		t.Fatalf("unexpected gdlint cmd: %v", missing[2].Command)
	}
	if !reflect.DeepEqual(missing[3].Command, []string{"go", "install", "github.com/rhysd/actionlint/cmd/actionlint@latest"}) {
		t.Fatalf("unexpected actionlint cmd: %v", missing[3].Command)
	}
	if missing[4].ManualHint == "" || len(missing[4].Command) != 0 {
		t.Fatalf("expected manual clang-tidy step, got %+v", missing[4])
	}
	if strings.Contains(strings.ToLower(missing[4].ManualHint), "sudo") {
		t.Fatalf("manual hint must not contain sudo: %q", missing[4].ManualHint)
	}

	noInstallers := PlanDeps(info, opts, fakeLookPath())
	for _, step := range noInstallers {
		if step.ManualHint == "" || len(step.Command) != 0 {
			t.Fatalf("expected manual fallback when installer binary missing, got %+v", step)
		}
	}
}

func TestPlanDeps_PythonToolFallback(t *testing.T) {
	info := RepoInfo{Root: t.TempDir()}
	opts := []Option{{ID: "py-ruff", Enabled: true}, {ID: "gd-gdlint", Enabled: true}}
	cases := []struct {
		name    string
		present []string
		want    [][]string
	}{
		{
			name:    "prefers uv",
			present: []string{"uv", "pipx"},
			want: [][]string{
				{"uv", "tool", "install", "ruff"},
				{"uv", "tool", "install", "gdtoolkit"},
			},
		},
		{
			name:    "falls back to pipx",
			present: []string{"pipx"},
			want: [][]string{
				{"pipx", "install", "ruff"},
				{"pipx", "install", "gdtoolkit"},
			},
		},
		{
			name:    "falls back to pip",
			present: []string{"python3"},
			want: [][]string{
				{"python3", "-m", "pip", "install", "--user", "ruff"},
				{"python3", "-m", "pip", "install", "--user", "gdtoolkit"},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			steps := PlanDeps(info, opts, fakeLookPath(tc.present...))
			if len(steps) != len(tc.want) {
				t.Fatalf("got %d steps, want %d", len(steps), len(tc.want))
			}
			for i, wantCmd := range tc.want {
				if !reflect.DeepEqual(steps[i].Command, wantCmd) {
					t.Fatalf("step %d cmd %v, want %v", i, steps[i].Command, wantCmd)
				}
			}
		})
	}
}

func TestInstallDeps_FailureContinues(t *testing.T) {
	root := t.TempDir()
	steps := []DepStep{
		{SourceID: "golangci-lint", Label: "golangci-lint", Dir: ".", Command: []string{"go", "install", "fail"}},
		{SourceID: "cpp-clang-tidy", Label: "clang-tidy", Dir: ".", ManualHint: "install clang-tidy via your system package manager"},
		{SourceID: "gh-actionlint", Label: "actionlint", Dir: ".", Command: []string{"go", "install", "ok"}},
	}
	var calls []recordedCmd
	results := InstallDeps(root, steps, false, func(dir string, args []string) error {
		calls = append(calls, recordedCmd{dir: dir, args: args})
		if args[2] == "fail" {
			return errors.New("boom")
		}
		return nil
	})
	if len(calls) != 2 {
		t.Fatalf("expected 2 executed commands, got %d", len(calls))
	}
	if results[0].Status != DepFailed || results[0].Err != "boom" {
		t.Fatalf("expected failed result, got %+v", results[0])
	}
	if results[1].Status != DepManual {
		t.Fatalf("expected manual result, got %+v", results[1])
	}
	if results[2].Status != DepInstalled {
		t.Fatalf("expected installed result, got %+v", results[2])
	}
	if !(Result{Deps: results}).HasFailedDeps() {
		t.Fatal("expected HasFailedDeps true")
	}

	escapeCalls := 0
	escRes := InstallDeps(root, []DepStep{{SourceID: "ts-eslint", Label: "eslint", Dir: "../outside", Command: []string{"npm", "install"}}}, false, func(string, []string) error {
		escapeCalls++
		return nil
	})
	if escapeCalls != 0 || len(escRes) != 1 || escRes[0].Status != DepFailed {
		t.Fatalf("expected path escape rejected without exec, got calls=%d res=%+v", escapeCalls, escRes)
	}
}

func TestRun_InteractiveInstallDeps(t *testing.T) {
	cases := []struct {
		name       string
		input      string
		wantCalls  int
		wantStatus DepStatus
	}{
		{name: "accepts install", input: "\ny\n", wantCalls: 1, wantStatus: DepInstalled},
		{name: "declines install", input: "\nn\n", wantCalls: 0, wantStatus: DepSkipped},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := initTestRepo(t)
			writeTestFile(t, root, "web/package.json", `{"dependencies":{"typescript":"5.7.0"}}`)
			writeTestFile(t, root, "web/pnpm-lock.yaml", "")
			commitAll(t, root)

			var calls []recordedCmd
			var out bytes.Buffer
			res, err := Run(Options{
				Dir:         root,
				Interactive: true,
				In:          strings.NewReader(tc.input),
				Out:         &out,
				LookPath:    fakeLookPath("actionlint", "pnpm"),
				RunCmd: func(dir string, args []string) error {
					calls = append(calls, recordedCmd{dir: dir, args: args})
					return nil
				},
			})
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if len(calls) != tc.wantCalls {
				t.Fatalf("got %d calls, want %d (out=%s)", len(calls), tc.wantCalls, out.String())
			}
			if len(res.Deps) != 1 || res.Deps[0].Status != tc.wantStatus {
				t.Fatalf("unexpected deps: %+v", res.Deps)
			}
			if tc.wantCalls == 1 && calls[0].dir != filepath.Join(root, "web") {
				t.Fatalf("expected cwd %s, got %s", filepath.Join(root, "web"), calls[0].dir)
			}
			if !strings.Contains(out.String(), "Install missing linter dependencies now? [y/N]: ") {
				t.Fatalf("missing prompt in output:\n%s", out.String())
			}
		})
	}
}

func TestRun_InstallDepsAndDryRun(t *testing.T) {
	root := initTestRepo(t)
	writeTestFile(t, root, "go.mod", "module example.com/app\n\ngo 1.24\n")
	writeTestFile(t, root, "main.go", "package main\nfunc main() {}\n")
	commitAll(t, root)

	drySkipRes, err := Run(Options{
		Dir:      root,
		Yes:      true,
		DryRun:   true,
		LookPath: fakeLookPath("go"),
	})
	if err != nil {
		t.Fatalf("dry-run skip Run: %v", err)
	}
	if len(drySkipRes.Deps) != 1 || drySkipRes.Deps[0].Status != DepSkipped {
		t.Fatalf("expected skipped dep for --yes --dry-run without --install-deps, got %+v", drySkipRes.Deps)
	}

	var calls []recordedCmd
	dryRes, err := Run(Options{
		Dir:         root,
		Yes:         true,
		DryRun:      true,
		InstallDeps: true,
		LookPath:    fakeLookPath("go"),
		RunCmd: func(dir string, args []string) error {
			calls = append(calls, recordedCmd{dir: dir, args: args})
			return nil
		},
	})
	if err != nil {
		t.Fatalf("dry-run Run: %v", err)
	}
	if len(calls) != 0 {
		t.Fatalf("dry-run must not execute commands, got %+v", calls)
	}
	if len(dryRes.Deps) != 1 || dryRes.Deps[0].Status != DepPlanned {
		t.Fatalf("expected planned dep, got %+v", dryRes.Deps)
	}

	res, err := Run(Options{
		Dir:         root,
		Yes:         true,
		InstallDeps: true,
		LookPath:    fakeLookPath("go"),
		RunCmd: func(dir string, args []string) error {
			calls = append(calls, recordedCmd{dir: dir, args: args})
			return nil
		},
	})
	if err != nil {
		t.Fatalf("install Run: %v", err)
	}
	if len(calls) != 1 || !reflect.DeepEqual(calls[0].args, []string{"go", "install", "github.com/rhysd/actionlint/cmd/actionlint@latest"}) {
		t.Fatalf("unexpected executed commands: %+v", calls)
	}
	if len(res.Deps) != 1 || res.Deps[0].Status != DepInstalled {
		t.Fatalf("expected installed dep, got %+v", res.Deps)
	}

	var summary bytes.Buffer
	RenderSummary(&summary, res)
	if !strings.Contains(summary.String(), "Dependencies:") || !strings.Contains(summary.String(), "installed actionlint") {
		t.Fatalf("unexpected summary:\n%s", summary.String())
	}
}
