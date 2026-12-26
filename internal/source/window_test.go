package source

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func gitCommitAt(t *testing.T, repo, file, content string, ts int64) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(repo, file), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	add := exec.Command("git", "-C", repo, "add", file)
	if out, err := add.CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, out)
	}
	dateStr := fmt.Sprintf("%d +0000", ts)
	c := exec.Command("git", "-C", repo, "commit", "-m", file+" "+content)
	c.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
		"GIT_AUTHOR_DATE="+dateStr,
		"GIT_COMMITTER_DATE="+dateStr,
	)
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v\n%s", err, out)
	}
	sha, err := exec.Command("git", "-C", repo, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(sha[:len(sha)-1])
}

func TestWindowSpan(t *testing.T) {
	repo := t.TempDir()
	if out, err := exec.Command("git", "-C", repo, "init", "-b", "main").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	day := int64(24 * 3600)
	base := int64(1700000000)

	c0 := gitCommitAt(t, repo, "a.go", "package a\n// 0\n", base)
	// Single-commit repo returns count 0.
	if b, h, n, err := WindowSpan(repo, "HEAD", 5, 14*24*time.Hour); err != nil || n != 0 || b != c0 || h != c0 {
		t.Fatalf("single commit WindowSpan = (%s,%s,%d,%v), want (%s,%s,0,nil)", b, h, n, err, c0, c0)
	}

	c1 := gitCommitAt(t, repo, "a.go", "package a\n// 1\n", base+10*day)
	_ = gitCommitAt(t, repo, "a.go", "package a\n// 2\n", base+20*day)
	c3 := gitCommitAt(t, repo, "a.go", "package a\n// 3\n", base+25*day)

	// Commits-only: 2 commits -> base=c1, count=2
	b, h, n, err := WindowSpan(repo, "HEAD", 2, 0)
	if err != nil || b != c1 || h != c3 || n != 2 {
		t.Fatalf("commits-only = (%s,%s,%d,%v), want (%s,%s,2,nil)", b, h, n, err, c1, c3)
	}

	// Time-only: 14d from day 25 -> cutoff day 11; commits inside window are c2(20), c3(25) -> base=c1(10), count=2
	b, h, n, err = WindowSpan(repo, "HEAD", 0, 14*24*time.Hour)
	if err != nil || b != c1 || h != c3 || n != 2 {
		t.Fatalf("time-only 14d = (%s,%s,%d,%v), want (%s,%s,2,nil)", b, h, n, err, c1, c3)
	}

	// Both commits=1 and since=14d -> pick earlier base (c1, count=2)
	b, h, n, err = WindowSpan(repo, "HEAD", 1, 14*24*time.Hour)
	if err != nil || b != c1 || h != c3 || n != 2 {
		t.Fatalf("both (since earlier) = (%s,%s,%d,%v), want (%s,%s,2,nil)", b, h, n, err, c1, c3)
	}

	// Both commits=3 and since=6d -> pick earlier base (c0, count=3)
	b, h, n, err = WindowSpan(repo, "HEAD", 3, 6*24*time.Hour)
	if err != nil || b != c0 || h != c3 || n != 3 {
		t.Fatalf("both (commits earlier) = (%s,%s,%d,%v), want (%s,%s,3,nil)", b, h, n, err, c0, c3)
	}
}
