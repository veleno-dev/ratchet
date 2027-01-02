package setup

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlanLint_GoTSAndWorkflows(t *testing.T) {
	repo := initTestRepo(t)
	writeTestFile(t, repo, "go.mod", "module example.com/app\n\ngo 1.24\n")
	writeTestFile(t, repo, "main.go", "package main\nfunc main() {}\n")
	writeTestFile(t, repo, ".golangci.yml", "version: \"2\"\n")
	writeTestFile(t, repo, "web/package.json", `{"devDependencies":{"@biomejs/biome":"1.9.0"}}`)
	writeTestFile(t, repo, "web/bun.lock", "")
	writeTestFile(t, repo, "web/biome.json", `{}`)
	writeTestFile(t, repo, "web/app.ts", "export const x = 1\n")
	writeTestFile(t, repo, ".github/workflows/ci.yml", "name: ci\n")
	commitAll(t, repo)

	info, err := Detect(repo)
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}
	steps, err := PlanLint(info, LintOptions{})
	if err != nil {
		t.Fatalf("PlanLint: %v", err)
	}
	ids := make([]string, len(steps))
	for i, s := range steps {
		ids[i] = s.ID
	}
	got := strings.Join(ids, ",")
	want := "go-fmt,go-vet,golangci-lint,ts-biome,gh-actionlint"
	if got != want {
		t.Fatalf("planned linters = %q, want %q", got, want)
	}
	if steps[3].Command[0] != "bunx" || steps[3].Dir != "web" {
		t.Fatalf("unexpected biome command/dir: %+v", steps[3])
	}
}

func TestRunLint_PassFailAndMissingBinary(t *testing.T) {
	repo := initTestRepo(t)
	writeTestFile(t, repo, "go.mod", "module example.com/app\n\ngo 1.24\n")
	writeTestFile(t, repo, "main.go", "package main\nfunc main() {}\n")
	commitAll(t, repo)

	t.Run("all_pass", func(t *testing.T) {
		var out bytes.Buffer
		res, err := RunLint(LintOptions{
			Dir:      repo,
			Out:      &out,
			LookPath: func(bin string) (string, error) { return "/usr/bin/" + bin, nil },
			RunCmd:   func(dir string, args []string) (string, error) { return "", nil },
		})
		if err != nil || res.FailedCount() != 0 {
			t.Fatalf("expected pass, err=%v failed=%d out:\n%s", err, res.FailedCount(), out.String())
		}
		if !strings.Contains(out.String(), "PASS  2/2 linters") {
			t.Fatalf("unexpected output:\n%s", out.String())
		}
	})

	t.Run("unformatted_gofmt_fails", func(t *testing.T) {
		var out bytes.Buffer
		res, err := RunLint(LintOptions{
			Dir:      repo,
			Only:     []string{"go-fmt"},
			Out:      &out,
			LookPath: func(bin string) (string, error) { return "/usr/bin/" + bin, nil },
			RunCmd:   func(dir string, args []string) (string, error) { return "main.go\n", nil },
		})
		if err != nil || res.FailedCount() != 1 {
			t.Fatalf("expected go-fmt fail, err=%v failed=%d", err, res.FailedCount())
		}
		if !strings.Contains(out.String(), "FAIL  go-fmt") || !strings.Contains(out.String(), "main.go") {
			t.Fatalf("unexpected output:\n%s", out.String())
		}
	})

	t.Run("missing_binary_fails", func(t *testing.T) {
		var out bytes.Buffer
		res, err := RunLint(LintOptions{
			Dir:      repo,
			Only:     []string{"go-vet"},
			Out:      &out,
			LookPath: func(string) (string, error) { return "", errors.New("not found") },
		})
		if err != nil || res.FailedCount() != 1 {
			t.Fatalf("expected missing binary fail, err=%v failed=%d", err, res.FailedCount())
		}
		if !strings.Contains(out.String(), "not found on PATH") {
			t.Fatalf("unexpected output:\n%s", out.String())
		}
	})

	t.Run("list_mode_skips_exec", func(t *testing.T) {
		var out bytes.Buffer
		ran := false
		res, err := RunLint(LintOptions{
			Dir:  repo,
			List: true,
			Out:  &out,
			RunCmd: func(dir string, args []string) (string, error) {
				ran = true
				return "", nil
			},
		})
		if err != nil || !res.Listed || ran {
			t.Fatalf("expected list mode without execution, err=%v listed=%v ran=%v", err, res.Listed, ran)
		}
		if !strings.Contains(out.String(), "go-fmt") || !strings.Contains(out.String(), "go-vet") {
			t.Fatalf("unexpected list output:\n%s", out.String())
		}
	})

	t.Run("unknown_only_rejected", func(t *testing.T) {
		if _, err := RunLint(LintOptions{Dir: repo, Only: []string{"bogus"}, Out: &bytes.Buffer{}}); err == nil {
			t.Fatal("expected error for unknown linter id")
		}
	})
}

func TestPlanLint_FixFlagAndPyRuff(t *testing.T) {
	repo := initTestRepo(t)
	writeTestFile(t, repo, "app.py", "x = 1\n")
	commitAll(t, repo)
	if err := os.WriteFile(filepath.Join(repo, "untracked.go"), []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := Detect(repo)
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}
	steps, err := PlanLint(info, LintOptions{Fix: true})
	if err != nil {
		t.Fatalf("PlanLint: %v", err)
	}
	if len(steps) != 1 || steps[0].ID != "py-ruff" || strings.Join(steps[0].Command, " ") != "ruff check . --fix" {
		t.Fatalf("unexpected steps: %+v", steps)
	}
}
