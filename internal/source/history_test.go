package source

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func gitCommitFiles(t *testing.T, repo string, files map[string]string, msg string) string {
	t.Helper()
	for rel, content := range files {
		full := filepath.Join(repo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command("git", "-C", repo, "add", rel).CombinedOutput(); err != nil {
			t.Fatalf("git add %s: %v\n%s", rel, err, out)
		}
	}
	cmd := exec.Command("git", "-C", repo, "commit", "-m", msg)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v\n%s", err, out)
	}
	sha, err := exec.Command("git", "-C", repo, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(sha[:len(sha)-1])
}

func initTestRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	if out, err := exec.Command("git", "-C", repo, "init", "-b", "main").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	return repo
}

func TestLoadHistory_Metrics(t *testing.T) {
	repo := initTestRepo(t)
	base := gitCommitFiles(t, repo, map[string]string{
		"cold.go":     "package p\nvar Cold = 1\n",
		"a.go":        "package p\nvar A = 1\n",
		"b.go":        "package p\nvar B = 1\n",
		"a_test.go":   "package p\n",
		"skip/ign.go": "package skip\n",
	}, "c0")
	// Prior commit touches a.go and b.go together.
	gitCommitFiles(t, repo, map[string]string{
		"a.go": "package p\nvar A = 2\n",
		"b.go": "package p\nvar B = 2\n",
	}, "c1")
	// Mega-commit exceeding maxCommitFiles=3 should be skipped for touches and co-changes.
	mega := map[string]string{}
	for i := 0; i < 4; i++ {
		mega[fmt.Sprintf("mega%d.go", i)] = "package p\n"
	}
	gitCommitFiles(t, repo, mega, "c2-mega")
	// Recent window (recentN=2): touches a.go, b.go, and creates new.go.
	gitCommitFiles(t, repo, map[string]string{
		"a.go":   "package p\nvar A = 3\n",
		"b.go":   "package p\nvar B = 3\n",
		"new.go": "package p\nvar New = 1\n",
	}, "c3")
	head := gitCommitFiles(t, repo, map[string]string{
		"a.go": "package p\nvar A = 4\n",
	}, "c4")

	stats, err := LoadHistory(HistoryOpts{
		Repo:           repo,
		Ref:            head,
		MaxCommits:     10,
		RecentN:        2,
		MaxCommitFiles: 3,
		Exclude:        []string{"skip/**"},
	})
	if err != nil {
		t.Fatalf("LoadHistory failed: %v", err)
	}
	if stats.Commits != 5 || stats.RecentCommits != 2 || stats.PriorCommits != 3 {
		t.Fatalf("commit counts = (%d, %d, %d), want (5, 2, 3)", stats.Commits, stats.RecentCommits, stats.PriorCommits)
	}
	if stats.FileTouches["a.go"] != 4 || stats.RecentTouches["a.go"] != 2 || stats.PriorTouches["a.go"] != 2 {
		t.Fatalf("a.go touches = (total:%d, recent:%d, prior:%d), want (4, 2, 2)",
			stats.FileTouches["a.go"], stats.RecentTouches["a.go"], stats.PriorTouches["a.go"])
	}
	if stats.FileTouches["a_test.go"] != 0 || stats.FileTouches["skip/ign.go"] != 0 {
		t.Fatalf("test or excluded files counted: %+v", stats.FileTouches)
	}
	if stats.FileTouches["mega0.go"] != 0 || stats.CoChanges[FilePair{A: "mega0.go", B: "mega1.go"}] != 0 {
		t.Fatalf("mega-commit was not skipped: touches=%d cochanges=%d",
			stats.FileTouches["mega0.go"], stats.CoChanges[FilePair{A: "mega0.go", B: "mega1.go"}])
	}
	if got := stats.CoChanges[FilePair{A: "a.go", B: "b.go"}]; got != 3 {
		t.Fatalf("co-change (a.go, b.go) = %d, want 3", got)
	}
	if !stats.PreRecentFiles["cold.go"] || !stats.PreRecentFiles["a.go"] {
		t.Fatalf("expected cold.go and a.go in PreRecentFiles: %+v", stats.PreRecentFiles)
	}
	if stats.PreRecentFiles["new.go"] {
		t.Fatalf("expected new.go absent from PreRecentFiles: %+v", stats.PreRecentFiles)
	}

	// Empty virtual commit must be a no-op.
	AddVirtualCommit(&stats, nil, 3)
	AddVirtualCommit(&stats, map[string]bool{}, 3)
	if stats.Commits != 5 || stats.RecentCommits != 2 {
		t.Fatalf("empty virtual commit incremented counts: (%d, %d)", stats.Commits, stats.RecentCommits)
	}
	// AddVirtualCommit increments recent window and co-changes; skips mega-commits.
	AddVirtualCommit(&stats, map[string]bool{"a.go": true, "b.go": true}, 3)
	if stats.Commits != 6 || stats.RecentCommits != 3 || stats.RecentTouches["a.go"] != 3 || stats.CoChanges[FilePair{A: "a.go", B: "b.go"}] != 4 {
		t.Fatalf("unexpected stats after virtual commit: %+v", stats)
	}
	AddVirtualCommit(&stats, map[string]bool{"x1.go": true, "x2.go": true, "x3.go": true, "x4.go": true}, 3)
	if stats.FileTouches["x1.go"] != 0 {
		t.Fatalf("virtual mega-commit was not skipped: %+v", stats.FileTouches)
	}

	changed, err := ChangedProdFiles(repo, base, head, []string{"skip/**"})
	if err != nil {
		t.Fatalf("ChangedProdFiles failed: %v", err)
	}
	if !changed["a.go"] || !changed["b.go"] || !changed["new.go"] || changed["cold.go"] || changed["a_test.go"] || changed["skip/ign.go"] {
		t.Fatalf("unexpected ChangedProdFiles: %+v", changed)
	}
}

func TestChangedProdFiles_IncludesUntracked(t *testing.T) {
	repo := initTestRepo(t)
	base := gitCommitFiles(t, repo, map[string]string{
		"a.go": "package p\n",
	}, "init")
	if err := os.WriteFile(filepath.Join(repo, "untracked.go"), []byte("package p\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "untracked_test.go"), []byte("package p\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	changed, err := ChangedProdFiles(repo, base, "", nil)
	if err != nil {
		t.Fatalf("ChangedProdFiles failed: %v", err)
	}
	if !changed["untracked.go"] || changed["untracked_test.go"] || changed["a.go"] {
		t.Fatalf("unexpected ChangedProdFiles with untracked: %+v", changed)
	}
}
