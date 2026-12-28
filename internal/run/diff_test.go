package run

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"
)

func TestWindow_PRHistoryCleanup(t *testing.T) {
	repo := t.TempDir()
	if out, err := exec.Command("git", "-C", repo, "init", "-b", "main").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	base := int64(1700000000)
	cfgYAML := "version: 1\nquality:\n  churn_hotspot: error\n  hotspot_min_churn: 3\n  hotspot_min_cognitive: 1\n  temp_spike: off\n  temporal_coupling: off\n"
	hotBody := func(extra string) string {
		return "package a\nfunc Hot(x int) int {\n\tif x > 0 {\n\t\treturn x\n\t}\n\treturn 0\n}\n" + extra
	}
	commitFiles(t, repo, map[string]string{
		"ratchet.yaml":    cfgYAML,
		"go.mod":          "module example.com/app\n",
		"internal/a/a.go": hotBody("// line 1\n// line 2\n// line 3\n"),
	}, base)
	commitFiles(t, repo, map[string]string{
		"internal/a/a.go": hotBody("var v1 = 1\nvar v2 = 2\nvar v3 = 3\n"),
	}, base+3600)

	// Branch PR has 1 commit on internal/a/a.go (total 3 commits on HEAD, 2 on main).
	// On a clean worktree, Diff with headRef=="" must NOT add a 4th virtual commit.
	if out, err := exec.Command("git", "-C", repo, "checkout", "-q", "-b", "cleanup").CombinedOutput(); err != nil {
		t.Fatalf("git checkout: %v\n%s", err, out)
	}
	// First make main itself hit churn_hotspot (3 commits on main) so baseWin is red.
	if out, err := exec.Command("git", "-C", repo, "checkout", "-q", "main").CombinedOutput(); err != nil {
		t.Fatalf("git checkout main: %v\n%s", err, out)
	}
	commitFiles(t, repo, map[string]string{
		"internal/a/a.go": hotBody("var v1 = 1\nvar v2 = 2\nvar v3 = 3\nvar v4 = 4\n"),
	}, base+7200)

	// Create cleanup PR that deletes lines and simplifies Hot so cognitive drops to 0.
	if out, err := exec.Command("git", "-C", repo, "checkout", "-q", "-B", "cleanup").CombinedOutput(); err != nil {
		t.Fatalf("git checkout -B cleanup: %v\n%s", err, out)
	}
	commitFiles(t, repo, map[string]string{
		"internal/a/a.go": "package a\nfunc Hot(x int) int { return x }\n",
	}, base+10800)

	var buf bytes.Buffer
	code, err := Window(&buf, WindowOpts{Dir: repo, Base: "main", Head: "cleanup", Format: "text"})
	if err != nil || code != 0 {
		t.Fatalf("cleanup PR fixing churn-hotspot should pass: code=%d err=%v\n%s", code, err, buf.String())
	}

	// Clean worktree on main with a non-hotspot file (2 touches on main, threshold=3):
	// diff --base HEAD~1 on clean worktree must NOT add a virtual commit to push touches 2 -> 3.
	if out, err := exec.Command("git", "-C", repo, "checkout", "-q", "main").CombinedOutput(); err != nil {
		t.Fatalf("git checkout main: %v\n%s", err, out)
	}
	commitFiles(t, repo, map[string]string{
		"internal/b/b.go": hotBody("var b1 = 1\n"),
	}, base+14400)
	commitFiles(t, repo, map[string]string{
		"internal/b/b.go": hotBody("var b1 = 2\n"),
	}, base+18000)

	buf.Reset()
	code, err = Diff(&buf, DiffOpts{Dir: repo, Base: "HEAD~1", Format: "text"})
	if err != nil || code != 0 {
		t.Fatalf("clean worktree diff should not double-count committed file: code=%d err=%v\n%s", code, err, buf.String())
	}
	if strings.Contains(buf.String(), "churn-hotspot") {
		t.Fatalf("unexpected churn-hotspot on 2-touch file in clean worktree:\n%s", buf.String())
	}
}
