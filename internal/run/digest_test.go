package run

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/veleno-dev/ratchet/internal/config"
)

func TestRenderContractDigest_Sections(t *testing.T) {
	cfg := config.Default()
	cfg.Protect = []config.ProtectRule{{Path: "cmd/*", AllowFiles: []string{"main.go"}, MaxFiles: 1, MaxLOC: 300}}
	cfg.Freeze = []config.FreezeRule{{Path: "legacy"}}
	cfg.AppendOnly = []config.AppendOnlyRule{{Path: "migrations/**"}}
	cfg.ForbidImports = []config.ImportRule{{From: "a/**", To: "b/**"}}
	cfg.MustBeInSync = []config.SyncGroupRule{{Paths: []string{"a.yaml", "b/"}}}
	cfg.ChangedWith = []config.ChangedWithRule{{When: "schema", Expect: "migrations"}}

	got := RenderContractDigest(cfg)
	for _, want := range []string{
		DigestStartMarker,
		"Caps: cmd_loc=1000",
		"Window: commits=15",
		"Protect: cmd/*",
		"Freeze: legacy",
		"Append-only: migrations/** (error)",
		"Forbid imports: a/** -> b/**",
		"Must be in sync: [a.yaml, b/] (error)",
		"Changed with: schema -> migrations (error)",
		"Blocking quality rules:",
		DigestEndMarker,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("digest missing %q:\n%s", want, got)
		}
	}
}

func TestCheckDigestBytes_OptIn(t *testing.T) {
	cfg := config.Default()
	if viol := CheckDigestBytes([]byte("# Agents\nNo markers.\n"), cfg, "AGENTS.md"); viol != nil {
		t.Fatalf("expected nil without markers, got %+v", viol)
	}
	fresh := RenderContractDigest(cfg) + "\n"
	if viol := CheckDigestBytes([]byte(fresh), cfg, "AGENTS.md"); viol != nil {
		t.Fatalf("expected nil for fresh digest, got %+v", viol)
	}
	stale := DigestStartMarker + "\nold\n" + DigestEndMarker + "\n"
	viol := CheckDigestBytes([]byte(stale), cfg, "AGENTS.md")
	if viol == nil || viol.Rule != "contract-digest" || viol.Severity != "error" {
		t.Fatalf("expected contract-digest error, got %+v", viol)
	}
}

func TestDigest_WriteAndCheck(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "AGENTS.md")
	var buf bytes.Buffer

	if code, err := Digest(&buf, DigestOpts{Dir: dir, CheckPath: target}); err != nil || code != 1 {
		t.Fatalf("check missing: code=%d err=%v, want 1/nil", code, err)
	}
	if code, err := Digest(&buf, DigestOpts{Dir: dir, WritePath: target}); err != nil || code != 0 {
		t.Fatalf("write create: code=%d err=%v, want 0/nil", code, err)
	}
	if code, err := Digest(&buf, DigestOpts{Dir: dir, CheckPath: target}); err != nil || code != 0 {
		t.Fatalf("check fresh: code=%d err=%v, want 0/nil", code, err)
	}

	content := "# Header\n\n" + DigestStartMarker + "\nstale\n" + DigestEndMarker + "\n\n# Footer\n"
	if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, err := Digest(&buf, DigestOpts{Dir: dir, CheckPath: target}); err != nil || code != 1 {
		t.Fatalf("check stale: code=%d err=%v, want 1/nil", code, err)
	}
	if code, err := Digest(&buf, DigestOpts{Dir: dir, WritePath: target}); err != nil || code != 0 {
		t.Fatalf("write replace: code=%d err=%v, want 0/nil", code, err)
	}
	updated, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(updated), "# Header\n\n") || !strings.HasSuffix(string(updated), "\n\n# Footer\n") {
		t.Fatalf("surrounding content was altered:\n%s", updated)
	}
}

func runGitCmd(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestDiff_ContractsDigestAndBless(t *testing.T) {
	dir := t.TempDir()
	runGitCmd(t, dir, "init", "-b", "main")

	writeFile := func(rel, content string) {
		t.Helper()
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	writeFile("ratchet.yaml", "version: 1\nappend_only:\n  - path: \"log.txt\"\n")
	writeFile("main.go", "package main\nfunc main() {}\n")
	writeFile("log.txt", "line1\nline2\n")
	writeFile("AGENTS.md", DigestStartMarker+"\nstale\n"+DigestEndMarker+"\n")
	runGitCmd(t, dir, "add", ".")
	runGitCmd(t, dir, "commit", "-m", "base")

	writeFile("log.txt", "line1\nchanged\n")
	runGitCmd(t, dir, "add", "log.txt")
	runGitCmd(t, dir, "commit", "-m", "modify append-only")

	var out bytes.Buffer
	code, err := Diff(&out, DiffOpts{Dir: dir, Base: "HEAD~1", Head: "HEAD", Format: "text"})
	if err != nil || code != 1 {
		t.Fatalf("expected append-only fail (code 1), got code=%d err=%v out=%s", code, err, out.String())
	}
	if !strings.Contains(out.String(), "[append-only]") || !strings.Contains(out.String(), "[contract-digest]") {
		t.Fatalf("expected append-only and contract-digest in output:\n%s", out.String())
	}

	runGitCmd(t, dir, "commit", "--amend", "-m", "modify append-only\n\nRatchet-Bless: append-only log.txt intentional rewrite\nRatchet-Bless: contract-digest AGENTS.md deferred refresh")
	out.Reset()
	code, err = Diff(&out, DiffOpts{Dir: dir, Base: "HEAD~1", Head: "HEAD", Format: "text"})
	if err != nil || code != 0 {
		t.Fatalf("expected blessed diff pass (code 0), got code=%d err=%v out=%s", code, err, out.String())
	}
	if strings.Contains(out.String(), "[append-only]") || strings.Contains(out.String(), "[contract-digest]") {
		t.Fatalf("expected append-only and contract-digest suppressed by trailers:\n%s", out.String())
	}
}

func TestDigest_RejectsWriteAndCheckTogether(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "AGENTS.md")
	var buf bytes.Buffer
	code, err := Digest(&buf, DigestOpts{Dir: dir, WritePath: target, CheckPath: target})
	if err == nil || code != 2 {
		t.Fatalf("expected error (code 2) when both WritePath and CheckPath set, got code=%d err=%v", code, err)
	}
}

func TestDigest_WriteFailsOnUnclosedMarker(t *testing.T) {
	cases := []struct {
		name    string
		content string
	}{
		{"missing end marker", "# Doc\n" + DigestStartMarker + "\nold\n"},
		{"end before start", DigestEndMarker + "\n" + DigestStartMarker + "\nold\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			target := filepath.Join(dir, "AGENTS.md")
			if err := os.WriteFile(target, []byte(tc.content), 0o644); err != nil {
				t.Fatal(err)
			}
			var buf bytes.Buffer
			code, err := Digest(&buf, DigestOpts{Dir: dir, WritePath: target})
			if err == nil || code != 2 {
				t.Fatalf("expected error (code 2), got code=%d err=%v", code, err)
			}
			got, readErr := os.ReadFile(target)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if string(got) != tc.content {
				t.Fatalf("file was modified on error:\ngot:  %q\nwant: %q", string(got), tc.content)
			}
		})
	}
}

func TestWindowPR_BlessAfterGate(t *testing.T) {
	dir := t.TempDir()
	runGitCmd(t, dir, "init", "-b", "main")

	writeFile := func(rel, content string) {
		t.Helper()
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	writeFile("ratchet.yaml", "version: 1\nwindow:\n  commits: 5\n  file_growth: 3\n")
	writeFile("a.go", "package p\nfunc a() {}\n")
	writeFile("b.go", "package p\nfunc b() {}\n")
	writeFile("c.go", "package p\nfunc c() {}\n")
	runGitCmd(t, dir, "add", ".")
	runGitCmd(t, dir, "commit", "-m", "initial")

	grown := func(prefix string) string {
		var b strings.Builder
		b.WriteString("package p\n")
		for i := 0; i < 10; i++ {
			b.WriteString("func " + prefix + string(rune('a'+i)) + "() {}\n")
		}
		return b.String()
	}

	// Make trunk red with two window-file-growth errors (a.go and b.go).
	writeFile("a.go", grown("a"))
	writeFile("b.go", grown("b"))
	runGitCmd(t, dir, "add", ".")
	runGitCmd(t, dir, "commit", "-m", "red trunk")
	baseRef := runGitCmd(t, dir, "rev-parse", "HEAD")

	// PR adds 1 prod line to c.go and blesses only a.go: must NOT trigger errorImproved and clear b.go.
	writeFile("c.go", "package p\nfunc c() {}\nfunc c2() {}\n")
	runGitCmd(t, dir, "add", "c.go")
	runGitCmd(t, dir, "commit", "-m", "pr change\n\nRatchet-Bless: window-file-growth a.go intentional")

	var out bytes.Buffer
	code, err := Window(&out, WindowOpts{Dir: dir, Base: baseRef, Head: "HEAD", Format: "text"})
	if err != nil || code != 1 {
		t.Fatalf("blessed red-trunk error must not clear unblessed error: code=%d err=%v\n%s", code, err, out.String())
	}
	if strings.Contains(out.String(), "a.go") || !strings.Contains(out.String(), "b.go") {
		t.Fatalf("expected a.go suppressed and b.go reported:\n%s", out.String())
	}

	// PR also introduces a new window-file-growth error on c.go while blessing a.go: must still fail.
	writeFile("c.go", grown("c"))
	runGitCmd(t, dir, "add", "c.go")
	runGitCmd(t, dir, "commit", "--amend", "-m", "pr new error\n\nRatchet-Bless: window-file-growth a.go intentional")

	out.Reset()
	code, err = Window(&out, WindowOpts{Dir: dir, Base: baseRef, Head: "HEAD", Format: "text"})
	if err != nil || code != 1 {
		t.Fatalf("red trunk + blessed error + new error must fail: code=%d err=%v\n%s", code, err, out.String())
	}
	if !strings.Contains(out.String(), "c.go") {
		t.Fatalf("expected new error on c.go in output:\n%s", out.String())
	}
}
