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
		"ratchet.yaml":    "version: 1\nquality:\n  mode: warn\n",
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
		t.Fatalf("Window warn-only: %v", err)
	}
	var passOut struct {
		Pass     bool `json:"pass"`
		Errors   int  `json:"errors"`
		Warnings int  `json:"warnings"`
	}
	if err := json.Unmarshal(passBuf.Bytes(), &passOut); err != nil {
		t.Fatalf("json unmarshal: %v\n%s", err, passBuf.String())
	}
	if code != 0 || !passOut.Pass || passOut.Errors != 0 || passOut.Warnings < 1 {
		t.Fatalf("expected warn-only exit 0: code=%d out=%+v\n%s", code, passOut, passBuf.String())
	}

	var failBuf bytes.Buffer
	code, err = Window(&failBuf, WindowOpts{Dir: repo, Ref: "HEAD", Commits: 1, Format: "json", FailOnWarn: true})
	if err != nil {
		t.Fatalf("Window fail-on-warn: %v", err)
	}
	var failOut struct {
		Pass     bool `json:"pass"`
		Errors   int  `json:"errors"`
		Warnings int  `json:"warnings"`
	}
	if err := json.Unmarshal(failBuf.Bytes(), &failOut); err != nil {
		t.Fatalf("json unmarshal: %v\n%s", err, failBuf.String())
	}
	if code != 1 || failOut.Pass || failOut.Errors != 0 || failOut.Warnings < 1 {
		t.Fatalf("expected fail-on-warn exit 1: code=%d out=%+v\n%s", code, failOut, failBuf.String())
	}

	// Replay --check window must keep warn-only quality findings as PASS (no ALERT / FirstAlert).
	var rbuf bytes.Buffer
	code, err = Replay(&rbuf, ReplayOpts{
		Dir: repo, Ref: "HEAD", Step: 1, Limit: 0, Check: "window", Commits: 1, Format: "json",
	})
	if err != nil || code != 0 {
		t.Fatalf("Replay warn-only failed: code=%d err=%v", code, err)
	}
	var res render.ReplayResult
	if err := json.Unmarshal(rbuf.Bytes(), &res); err != nil {
		t.Fatalf("replay json unmarshal: %v\n%s", err, rbuf.String())
	}
	if res.AlertCheckpoints != 0 || res.FirstAlert != nil || res.Points[1].Status != "PASS" {
		t.Fatalf("expected replay warn-only PASS: alerts=%d first=%+v p1=%s",
			res.AlertCheckpoints, res.FirstAlert, res.Points[1].Status)
	}
}
