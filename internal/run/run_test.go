package run

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/veleno-dev/ratchet/internal/render"
)

func commitFiles(t *testing.T, repo string, files map[string]string, ts int64) {
	t.Helper()
	for p, content := range files {
		full := filepath.Join(repo, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.Command("git", "-C", repo, "add", "-A").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, out)
	}
	dateStr := fmt.Sprintf("%d +0000", ts)
	c := exec.Command("git", "-C", repo, "commit", "-m", "commit")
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
}

func TestReplayCheckWindowAndWindowSince(t *testing.T) {
	repo := t.TempDir()
	if out, err := exec.Command("git", "-C", repo, "init", "-b", "main").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	base := int64(1700000000)
	day := int64(24 * 3600)

	commitFiles(t, repo, map[string]string{
		"ratchet.yaml":    "version: 1\ncaps:\n  file_loc: 20\n  cmd_loc: 20\nwindow:\n  file_growth: 100\n",
		"go.mod":          "module example.com/app\n",
		"cmd/app/main.go": "package main\nfunc main() {}\n",
		"internal/a/a.go": "package a\n" + strings.Repeat("var x = 1\n", 5),
	}, base)
	// Commit 2 crosses file_loc cap (6 -> 25).
	commitFiles(t, repo, map[string]string{
		"internal/a/a.go": "package a\n" + strings.Repeat("var x = 1\n", 24),
	}, base+5*day)
	// Commit 3 keeps growing slightly.
	commitFiles(t, repo, map[string]string{
		"internal/a/a.go": "package a\n" + strings.Repeat("var x = 1\n", 28),
	}, base+25*day)

	// replay --check window json with --limit 0 (full history)
	var jbuf bytes.Buffer
	code, err := Replay(&jbuf, ReplayOpts{
		Dir: repo, Ref: "HEAD", Step: 1, Limit: 0, Check: "window", Commits: 1, Format: "json", MA: 2, Name: "testrepo",
	})
	if err != nil || code != 0 {
		t.Fatalf("Replay json failed: code=%d err=%v", code, err)
	}
	var res render.ReplayResult
	if err := json.Unmarshal(jbuf.Bytes(), &res); err != nil {
		t.Fatalf("json unmarshal: %v\n%s", err, jbuf.String())
	}
	if res.Repo != "testrepo" || res.Ref != "HEAD" || res.MAWindow != 2 {
		t.Fatalf("unexpected replay metadata: repo=%q ref=%q ma=%d", res.Repo, res.Ref, res.MAWindow)
	}
	if res.Points[0].Unix == 0 || res.Points[1].DeltaCommits != 1 || res.Points[1].VelPerCommit <= 0 {
		t.Fatalf("expected populated Unix and trend fields: p0=%+v p1=%+v", res.Points[0], res.Points[1])
	}
	if res.Check != "window" || len(res.Points) != 3 {
		t.Fatalf("unexpected replay result: check=%q points=%d", res.Check, len(res.Points))
	}
	if res.Points[0].Status != "SKIP" || res.Points[1].Status != "ALERT" {
		t.Fatalf("unexpected statuses: p0=%s p1=%s", res.Points[0].Status, res.Points[1].Status)
	}
	if res.WindowRuleCounts["window-file-creep"] == 0 {
		t.Fatalf("expected window-file-creep in rule counts: %+v", res.WindowRuleCounts)
	}
	if res.FirstAlert == nil || res.FirstAlert.Index != 2 {
		t.Fatalf("unexpected first alert: %+v", res.FirstAlert)
	}

	// replay --format html
	var hbuf bytes.Buffer
	code, err = Replay(&hbuf, ReplayOpts{
		Dir: repo, Ref: "HEAD", Step: 1, Limit: 0, Check: "window", Commits: 1, Format: "html", MA: 2, Name: "testrepo",
	})
	if err != nil || code != 0 {
		t.Fatalf("Replay html failed: code=%d err=%v", code, err)
	}
	if !strings.Contains(hbuf.String(), "<!DOCTYPE html>") || !strings.Contains(hbuf.String(), "testrepo") {
		t.Fatalf("unexpected replay html output")
	}

	// replay --check window text
	var tbuf bytes.Buffer
	code, err = Replay(&tbuf, ReplayOpts{
		Dir: repo, Ref: "HEAD", Step: 1, Limit: 0, Check: "window", Since: "10d", Format: "text",
	})
	if err != nil || code != 0 {
		t.Fatalf("Replay text failed: code=%d err=%v", code, err)
	}
	out := tbuf.String()
	for _, want := range []string{"VEL/C", "MA", "ACC", "STATUS", "ALERT", "trend: peak_vel=", "window check:", "alert rules:", "first alert:"} {
		if !strings.Contains(out, want) {
			t.Errorf("replay text missing %q:\n%s", want, out)
		}
	}

	// ratchet chart CLI flow
	tmp := t.TempDir()
	j1 := filepath.Join(tmp, "r1.json")
	j2 := filepath.Join(tmp, "r2.json")
	outHTML := filepath.Join(tmp, "chart.html")
	if err := os.WriteFile(j1, jbuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	res2 := res
	res2.Repo = "second"
	b2, err := json.Marshal(res2)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(j2, b2, 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "run", "../../cmd/ratchet", "chart", "--out", outHTML, j1, j2)
	if cout, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ratchet chart failed: %v\n%s", err, cout)
	}
	chartBytes, err := os.ReadFile(outHTML)
	if err != nil {
		t.Fatal(err)
	}
	chartStr := string(chartBytes)
	for _, want := range []string{"ratchet chart: 2 repos", "testrepo", "second", "c-loc", "c-acc"} {
		if !strings.Contains(chartStr, want) {
			t.Errorf("chart HTML missing %q", want)
		}
	}

	// window --since 10d only includes commit 3 (commit 2 is 20 days before HEAD, so base=commit2, 25->29 already over cap, delta 4 -> PASS)
	var wbuf bytes.Buffer
	code, err = Window(&wbuf, WindowOpts{Dir: repo, Ref: "HEAD", Since: "10d", Format: "text"})
	if err != nil {
		t.Fatalf("Window --since failed: %v", err)
	}
	if code != 0 || !strings.Contains(wbuf.String(), "last 10d") {
		t.Fatalf("unexpected Window --since output: code=%d\n%s", code, wbuf.String())
	}
}

func TestWindow_FailOnWarn(t *testing.T) {
	repo := t.TempDir()
	if out, err := exec.Command("git", "-C", repo, "init", "-b", "main").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	base := int64(1700000000)
	day := int64(24 * 3600)

	commitFiles(t, repo, map[string]string{
		"ratchet.yaml":    "version: 1\nquality:\n  mode: off\n",
		"go.mod":          "module example.com/app\n",
		"cmd/app/main.go": "package main\nfunc main() {}\n",
		"internal/a/a.go": "package a\ntype Runner interface { Run() }\n",
	}, base)
	commitFiles(t, repo, map[string]string{
		"internal/a/a.go": "package a\ntype Runner interface { Run() }\ntype WorkerIface interface { Work() }\n",
	}, base+day)

	var passBuf bytes.Buffer
	code, err := Window(&passBuf, WindowOpts{Dir: repo, Ref: "HEAD", Commits: 1, Format: "json"})
	if err != nil {
		t.Fatalf("Window off-mode: %v", err)
	}
	var passOut struct {
		Pass   bool `json:"pass"`
		Errors int  `json:"errors"`
	}
	if err := json.Unmarshal(passBuf.Bytes(), &passOut); err != nil {
		t.Fatalf("json unmarshal: %v\n%s", err, passBuf.String())
	}
	if code != 0 || !passOut.Pass || passOut.Errors != 0 {
		t.Fatalf("expected off-mode exit 0: code=%d out=%+v\n%s", code, passOut, passBuf.String())
	}

	var rbuf bytes.Buffer
	code, err = Replay(&rbuf, ReplayOpts{
		Dir: repo, Ref: "HEAD", Step: 1, Limit: 0, Check: "window", Commits: 1, Format: "json",
	})
	if err != nil || code != 0 {
		t.Fatalf("Replay off-mode failed: code=%d err=%v", code, err)
	}
	var res render.ReplayResult
	if err := json.Unmarshal(rbuf.Bytes(), &res); err != nil {
		t.Fatalf("replay json unmarshal: %v\n%s", err, rbuf.String())
	}
	if res.AlertCheckpoints != 0 || res.FirstAlert != nil || res.Points[1].Status != "PASS" {
		t.Fatalf("expected replay off-mode PASS: alerts=%d first=%+v p1=%s",
			res.AlertCheckpoints, res.FirstAlert, res.Points[1].Status)
	}

	commitFiles(t, repo, map[string]string{
		"ratchet.yaml": "version: 1\nquality:\n  mode: error\n",
	}, base+2*day)

	var failBuf bytes.Buffer
	code, err = Window(&failBuf, WindowOpts{Dir: repo, Ref: "HEAD", Commits: 2, Format: "json"})
	if err != nil {
		t.Fatalf("Window error-mode: %v", err)
	}
	var failOut struct {
		Pass   bool `json:"pass"`
		Errors int  `json:"errors"`
	}
	if err := json.Unmarshal(failBuf.Bytes(), &failOut); err != nil {
		t.Fatalf("json unmarshal: %v\n%s", err, failBuf.String())
	}
	if code != 1 || failOut.Pass || failOut.Errors < 1 {
		t.Fatalf("expected error-mode exit 1: code=%d out=%+v\n%s", code, failOut, failBuf.String())
	}
}

func TestWindow_PRGate(t *testing.T) {
	repo := t.TempDir()
	if out, err := exec.Command("git", "-C", repo, "init", "-b", "main").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	base := int64(1700000000)
	day := int64(24 * 3600)

	commitFiles(t, repo, map[string]string{
		"ratchet.yaml":    "version: 1\ncaps:\n  file_loc: 20\n  cmd_loc: 20\nwindow:\n  commits: 5\n  file_growth: 100\n",
		"go.mod":          "module example.com/app\n",
		"cmd/app/main.go": "package main\nfunc main() {}\n",
		"internal/a/a.go": "package a\n" + strings.Repeat("var x = 1\n", 5),
	}, base)
	// Trunk commit pushes internal/a/a.go over file_loc cap (6 -> 25), turning window red.
	commitFiles(t, repo, map[string]string{
		"internal/a/a.go": "package a\n" + strings.Repeat("var x = 1\n", 24),
	}, base+day)

	runGit := func(args ...string) {
		t.Helper()
		full := append([]string{"-C", repo}, args...)
		if out, err := exec.Command("git", full...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}

	// Non-prod PR (docs only) while trunk window is red -> PASS with PRNote.
	runGit("checkout", "-q", "-b", "docs-pr")
	commitFiles(t, repo, map[string]string{"README.md": "docs update\n"}, base+2*day)
	var outBuf bytes.Buffer
	code, err := Window(&outBuf, WindowOpts{Dir: repo, Base: "main", Head: "docs-pr", Format: "text"})
	if err != nil || code != 0 || !strings.Contains(outBuf.String(), "base window red, PR changes no prod code") {
		t.Fatalf("non-prod PR: code=%d err=%v\n%s", code, err, outBuf.String())
	}

	// Feature PR adding prod code while trunk window is red -> FAIL.
	runGit("checkout", "-q", "-b", "feat-pr", "main")
	commitFiles(t, repo, map[string]string{
		"internal/b/b.go": "package b\n" + strings.Repeat("var y = 1\n", 5),
	}, base+2*day)
	outBuf.Reset()
	code, err = Window(&outBuf, WindowOpts{Dir: repo, Base: "main", Head: "feat-pr", Format: "text"})
	if err != nil || code != 1 {
		t.Fatalf("feature PR on red trunk: want code=1, got code=%d err=%v\n%s", code, err, outBuf.String())
	}

	// Cleanup PR shrinking the breached file in working tree -> PASS with PRNote.
	runGit("checkout", "-q", "main")
	shrunk := "package a\n" + strings.Repeat("var x = 1\n", 21)
	if err := os.WriteFile(filepath.Join(repo, "internal/a/a.go"), []byte(shrunk), 0o644); err != nil {
		t.Fatal(err)
	}
	outBuf.Reset()
	code, err = Window(&outBuf, WindowOpts{Dir: repo, Base: "main", Format: "json"})
	if err != nil || code != 0 {
		t.Fatalf("cleanup worktree PR: want code=0, got code=%d err=%v\n%s", code, err, outBuf.String())
	}
	var res struct {
		Pass   bool `json:"pass"`
		Errors int  `json:"errors"`
		Window struct {
			PRNote string `json:"pr_note"`
		} `json:"window"`
	}
	if err := json.Unmarshal(outBuf.Bytes(), &res); err != nil {
		t.Fatalf("json unmarshal: %v\n%s", err, outBuf.String())
	}
	if !res.Pass || res.Errors != 0 || !strings.Contains(res.Window.PRNote, "net-negative prod LOC") {
		t.Fatalf("unexpected cleanup json result: %+v", res)
	}

	// Untracked new prod file on red trunk must FAIL local working-tree window --base.
	if err := os.WriteFile(filepath.Join(repo, "internal/a/a.go"), []byte("package a\n"+strings.Repeat("var x = 1\n", 24)), 0o644); err != nil {
		t.Fatal(err)
	}
	untrackedPath := filepath.Join(repo, "internal/a/untracked.go")
	if err := os.WriteFile(untrackedPath, []byte("package a\n"+strings.Repeat("var u = 1\n", 15)), 0o644); err != nil {
		t.Fatal(err)
	}
	outBuf.Reset()
	code, err = Window(&outBuf, WindowOpts{Dir: repo, Base: "main", Format: "text"})
	if err != nil || code != 1 {
		t.Fatalf("untracked prod file on red trunk: want code=1, got code=%d err=%v\n%s", code, err, outBuf.String())
	}
	if err := os.Remove(untrackedPath); err != nil {
		t.Fatal(err)
	}

	// github format includes PRNote in stdout and GITHUB_STEP_SUMMARY.
	summaryFile := filepath.Join(t.TempDir(), "summary.md")
	t.Setenv("GITHUB_STEP_SUMMARY", summaryFile)
	outBuf.Reset()
	code, err = Window(&outBuf, WindowOpts{Dir: repo, Base: "main", Head: "docs-pr", Format: "github"})
	if err != nil || code != 0 || !strings.Contains(outBuf.String(), "base window red, PR changes no prod code") {
		t.Fatalf("github PRNote stdout: code=%d err=%v\n%s", code, err, outBuf.String())
	}
	summaryBytes, err := os.ReadFile(summaryFile)
	if err != nil || !strings.Contains(string(summaryBytes), "base window red, PR changes no prod code") {
		t.Fatalf("github PRNote summary: err=%v\n%s", err, string(summaryBytes))
	}
}

func TestWindow_PRGateSingleCommitBase(t *testing.T) {
	repo := t.TempDir()
	if out, err := exec.Command("git", "-C", repo, "init", "-b", "main").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	base := int64(1700000000)
	commitFiles(t, repo, map[string]string{
		"ratchet.yaml":    "version: 1\ncaps:\n  file_loc: 20\nwindow:\n  commits: 5\n",
		"go.mod":          "module example.com/app\n",
		"internal/a/a.go": "package a\n" + strings.Repeat("var x = 1\n", 5),
	}, base)
	if out, err := exec.Command("git", "-C", repo, "checkout", "-q", "-b", "pr1").CombinedOutput(); err != nil {
		t.Fatalf("git checkout: %v\n%s", err, out)
	}
	commitFiles(t, repo, map[string]string{
		"internal/a/a.go": "package a\n" + strings.Repeat("var x = 1\n", 30),
	}, base+3600)

	var outBuf bytes.Buffer
	code, err := Window(&outBuf, WindowOpts{Dir: repo, Base: "main", Head: "pr1", Format: "json"})
	if err != nil || code != 1 {
		t.Fatalf("single-commit base PR exceeding cap: want code=1, got code=%d err=%v\n%s", code, err, outBuf.String())
	}
	var res struct {
		Pass   bool `json:"pass"`
		Errors int  `json:"errors"`
	}
	if err := json.Unmarshal(outBuf.Bytes(), &res); err != nil {
		t.Fatalf("json unmarshal: %v\n%s", err, outBuf.String())
	}
	if res.Pass || res.Errors < 1 {
		t.Fatalf("expected failing json report, got %+v", res)
	}
}

func TestParseChannelRange_Base36(t *testing.T) {
	cases := []struct {
		raw     string
		want    [2]int
		wantErr bool
	}{
		{raw: "", want: [2]int{0, 0}},
		{raw: "0", want: [2]int{1, 1}},
		{raw: "z", want: [2]int{36, 36}},
		{raw: "6-9", want: [2]int{7, 10}},
		{raw: "a-f", want: [2]int{11, 16}},
		{raw: "A-Z", want: [2]int{11, 36}},
		{raw: "f-a", wantErr: true},
		{raw: "10-20", wantErr: true},
		{raw: "!", wantErr: true},
	}
	for _, tc := range cases {
		got, err := parseChannelRange(tc.raw)
		if tc.wantErr {
			if err == nil {
				t.Errorf("parseChannelRange(%q) = %v, want error", tc.raw, got)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("parseChannelRange(%q) = (%v, %v), want (%v, nil)", tc.raw, got, err, tc.want)
		}
	}
}

func TestReplayCache_HitAndConfigInvalidation(t *testing.T) {
	cacheHome := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheHome)
	t.Setenv("RATCHET_NO_CACHE", "")

	repo := t.TempDir()
	if out, err := exec.Command("git", "-C", repo, "init", "-b", "main").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	base := int64(1700000000)
	commitFiles(t, repo, map[string]string{
		"ratchet.yaml":    "version: 1\ncaps:\n  file_loc: 20\n",
		"go.mod":          "module example.com/app\n",
		"internal/a/a.go": "package a\nfunc F() int { return 1 }\n",
	}, base)
	commitFiles(t, repo, map[string]string{
		"internal/a/a.go": "package a\nfunc F() int { return 2 }\nfunc G() int { return 3 }\n",
	}, base+3600)

	cold, err := EvalReplay(ReplayOpts{Dir: repo, Ref: "HEAD", Step: 1})
	if err != nil {
		t.Fatalf("cold EvalReplay: %v", err)
	}
	warm, err := EvalReplay(ReplayOpts{Dir: repo, Ref: "HEAD", Step: 1})
	if err != nil {
		t.Fatalf("warm EvalReplay: %v", err)
	}
	coldJSON, _ := json.Marshal(cold)
	warmJSON, _ := json.Marshal(warm)
	if !bytes.Equal(coldJSON, warmJSON) {
		t.Fatalf("warm replay differed from cold:\ncold=%s\nwarm=%s", coldJSON, warmJSON)
	}

	root := filepath.Join(cacheHome, "ratchet", "replay-"+replayCacheSchema)
	dirs1, err := os.ReadDir(root)
	if err != nil || len(dirs1) != 1 {
		t.Fatalf("expected 1 cache config dir, got %v (err=%v)", dirs1, err)
	}
	entries, err := os.ReadDir(filepath.Join(root, dirs1[0].Name()))
	if err != nil || len(entries) < 3 {
		t.Fatalf("expected cached commit+diff entries, got %d (err=%v)", len(entries), err)
	}

	commitFiles(t, repo, map[string]string{
		"ratchet.yaml": "version: 1\ncaps:\n  file_loc: 30\n",
	}, base+7200)
	if _, err := EvalReplay(ReplayOpts{Dir: repo, Ref: "HEAD", Step: 1}); err != nil {
		t.Fatalf("reconfigured EvalReplay: %v", err)
	}
	dirs2, err := os.ReadDir(root)
	if err != nil || len(dirs2) != 2 {
		t.Fatalf("expected config change to create separate cache bucket, got %d dirs", len(dirs2))
	}

	noCacheHome := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", noCacheHome)
	t.Setenv("RATCHET_NO_CACHE", "1")
	if _, err := EvalReplay(ReplayOpts{Dir: repo, Ref: "HEAD", Step: 1}); err != nil {
		t.Fatalf("no-cache EvalReplay: %v", err)
	}
	if _, err := os.Stat(filepath.Join(noCacheHome, "ratchet")); !os.IsNotExist(err) {
		t.Fatalf("RATCHET_NO_CACHE=1 must not create cache dir")
	}
}
