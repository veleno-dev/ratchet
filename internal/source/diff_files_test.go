package source

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func runGit(t *testing.T, repo string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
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

func writeTestFile(t *testing.T, repo, relPath, content string) {
	t.Helper()
	full := filepath.Join(repo, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestChangedFilesAll_AnyTypeAndWorktree(t *testing.T) {
	repo := t.TempDir()
	runGit(t, repo, "init")
	writeTestFile(t, repo, "README.md", "v1\n")
	writeTestFile(t, repo, "old.txt", "gone\n")
	writeTestFile(t, repo, "rename_from.yaml", "key: 1\n")
	writeTestFile(t, repo, "gen/ignored.md", "skip\n")
	runGit(t, repo, "add", ".")
	runGit(t, repo, "commit", "-m", "initial")
	base := runGit(t, repo, "rev-parse", "HEAD")

	writeTestFile(t, repo, "README.md", "v2\n")
	writeTestFile(t, repo, "docs/guide.md", "new\n")
	writeTestFile(t, repo, "gen/ignored.md", "changed\n")
	runGit(t, repo, "rm", "old.txt")
	runGit(t, repo, "mv", "rename_from.yaml", "rename_to.yaml")
	runGit(t, repo, "add", ".")
	runGit(t, repo, "commit", "-m", "second")
	head := runGit(t, repo, "rev-parse", "HEAD")

	got, err := ChangedFilesAll(repo, base, head, []string{"gen/**"})
	if err != nil {
		t.Fatalf("ChangedFilesAll commit range failed: %v", err)
	}
	want := []string{"README.md", "docs/guide.md", "old.txt", "rename_from.yaml", "rename_to.yaml"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	writeTestFile(t, repo, "untracked.sql", "SELECT 1;\n")
	writeTestFile(t, repo, "gen/untracked.sql", "skip\n")
	gotWT, err := ChangedFilesAll(repo, head, "", []string{"gen/**"})
	if err != nil {
		t.Fatalf("ChangedFilesAll worktree failed: %v", err)
	}
	wantWT := []string{"untracked.sql"}
	if !reflect.DeepEqual(gotWT, wantWT) {
		t.Fatalf("got %v, want %v", gotWT, wantWT)
	}
}

func TestReadFileAtRef_GitAndWorktree(t *testing.T) {
	repo := t.TempDir()
	runGit(t, repo, "init")
	writeTestFile(t, repo, "notes.md", "committed\n")
	writeTestFile(t, repo, "docs/guide.md", "doc\n")
	runGit(t, repo, "add", ".")
	runGit(t, repo, "commit", "-m", "initial")
	ref := runGit(t, repo, "rev-parse", "HEAD")

	writeTestFile(t, repo, "notes.md", "modified\n")

	data, ok, err := ReadFileAtRef(repo, ref, "notes.md")
	if err != nil || !ok || string(data) != "committed\n" {
		t.Fatalf("git read got (%q, %v, %v)", data, ok, err)
	}
	data, ok, err = ReadFileAtRef(repo, "", "notes.md")
	if err != nil || !ok || string(data) != "modified\n" {
		t.Fatalf("worktree read got (%q, %v, %v)", data, ok, err)
	}
	data, ok, err = ReadFileAtRef(repo, ref, "missing.md")
	if err != nil || ok || data != nil {
		t.Fatalf("missing git file got (%v, %v, %v), want (nil, false, nil)", data, ok, err)
	}
	data, ok, err = ReadFileAtRef(repo, "", "missing.md")
	if err != nil || ok || data != nil {
		t.Fatalf("missing worktree file got (%v, %v, %v), want (nil, false, nil)", data, ok, err)
	}
	data, ok, err = ReadFileAtRef(repo, ref, "docs")
	if err != nil || ok || data != nil {
		t.Fatalf("git directory got (%v, %v, %v), want (nil, false, nil)", data, ok, err)
	}
	data, ok, err = ReadFileAtRef(repo, "", "docs")
	if err != nil || ok || data != nil {
		t.Fatalf("worktree directory got (%v, %v, %v), want (nil, false, nil)", data, ok, err)
	}
}

func TestCommitContext_RootAndTrailers(t *testing.T) {
	repo := t.TempDir()
	runGit(t, repo, "init")
	writeTestFile(t, repo, "a.txt", "1\n")
	runGit(t, repo, "add", ".")
	runGit(t, repo, "commit", "-m", "root commit")

	rootSHA, parentSHA, trailers, err := CommitContext(repo, "")
	if err != nil {
		t.Fatalf("CommitContext root failed: %v", err)
	}
	if len(rootSHA) != 40 || parentSHA != "" || len(trailers) != 0 {
		t.Fatalf("unexpected root context: head=%q parent=%q trailers=%v", rootSHA, parentSHA, trailers)
	}

	writeTestFile(t, repo, "a.txt", "2\n")
	runGit(t, repo, "add", ".")
	msg := "update file\n\nExample in commit body:\nRatchet-Bless: file-loc fake.go should be ignored\n\nStill body text.\n\nRatchet-Bless: append-only CHANGELOG.md typo fix\nratchet-bless: sync a.yaml intentional\nSigned-off-by: Test <test@example.com>"
	runGit(t, repo, "commit", "-m", msg)

	headSHA, parentSHA, trailers, err := CommitContext(repo, "HEAD")
	if err != nil {
		t.Fatalf("CommitContext head failed: %v", err)
	}
	if len(headSHA) != 40 || parentSHA != rootSHA {
		t.Fatalf("unexpected SHAs: head=%q parent=%q wantParent=%q", headSHA, parentSHA, rootSHA)
	}
	wantTrailers := []string{
		"Ratchet-Bless: append-only CHANGELOG.md typo fix",
		"ratchet-bless: sync a.yaml intentional",
	}
	if !reflect.DeepEqual(trailers, wantTrailers) {
		t.Fatalf("trailers = %v, want %v", trailers, wantTrailers)
	}
}
