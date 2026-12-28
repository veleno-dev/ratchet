package source

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

func collectNullPaths(out []byte, excludes []string, seen map[string]bool) {
	for _, entry := range bytes.Split(out, []byte{0}) {
		if len(entry) == 0 {
			continue
		}
		cleaned := path.Clean(string(entry))
		if cleaned != "." && !shouldSkipPath(cleaned, excludes) {
			seen[cleaned] = true
		}
	}
}

// ChangedFilesAll returns sorted unique changed, added, or deleted paths
// of any file type between baseRef and headRef (or working tree when headRef is empty).
func ChangedFilesAll(repo, baseRef, headRef string, excludes []string) ([]string, error) {
	args := []string{"-C", repo, "diff", "--name-only", "-z", "--no-renames", baseRef}
	if headRef != "" {
		args = append(args, headRef)
	}
	out, err := exec.Command("git", args...).Output()
	if err != nil {
		return nil, fmt.Errorf("git diff %s: %w", baseRef, err)
	}
	seen := map[string]bool{}
	collectNullPaths(out, excludes, seen)
	if headRef == "" {
		untracked, err := exec.Command("git", "-C", repo, "ls-files", "-z", "--others", "--exclude-standard").Output()
		if err != nil {
			return nil, fmt.Errorf("git ls-files untracked: %w", err)
		}
		collectNullPaths(untracked, excludes, seen)
	}
	paths := make([]string, 0, len(seen))
	for relPath := range seen {
		paths = append(paths, relPath)
	}
	sort.Strings(paths)
	return paths, nil
}

// ReadFileAtRef reads a file's bytes from a git ref, or from the working tree when ref is empty.
// Absent files and directories return (nil, false, nil).
func ReadFileAtRef(repo, ref, relPath string) ([]byte, bool, error) {
	cleaned := path.Clean(relPath)
	if ref == "" {
		fullPath := filepath.Join(repo, filepath.FromSlash(cleaned))
		info, err := os.Stat(fullPath)
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		if err != nil {
			return nil, false, err
		}
		if info.IsDir() {
			return nil, false, nil
		}
		data, err := os.ReadFile(fullPath)
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		if err != nil {
			return nil, false, err
		}
		return data, true, nil
	}
	var stdout, stderr bytes.Buffer
	cmd := exec.Command("git", "-C", repo, "cat-file", "blob", ref+":"+cleaned)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := stderr.String()
		if strings.Contains(msg, "does not exist in") || strings.Contains(msg, "exists on disk, but not in") || strings.Contains(msg, ": bad file") {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("git cat-file %s:%s: %s: %w", ref, cleaned, strings.TrimSpace(msg), err)
	}
	return stdout.Bytes(), true, nil
}

// CommitContext resolves the full commit SHA, its first parent SHA (empty on root commits),
// and raw Ratchet-Bless trailer lines from the commit message.
func CommitContext(repo, headRef string) (headSHA, parentSHA string, trailers []string, err error) {
	ref := headRef
	if ref == "" {
		ref = "HEAD"
	}
	out, err := exec.Command("git", "-C", repo, "rev-parse", "--verify", ref+"^{commit}").Output()
	if err != nil {
		return "", "", nil, fmt.Errorf("resolve commit %s: %w", ref, err)
	}
	headSHA = strings.TrimSpace(string(out))

	parentOut, err := exec.Command("git", "-C", repo, "rev-parse", "--verify", "--quiet", headSHA+"^1").Output()
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
			return "", "", nil, fmt.Errorf("resolve parent %s: %w", headSHA, err)
		}
	} else {
		parentSHA = strings.TrimSpace(string(parentOut))
	}

	rawTrailers, err := exec.Command("git", "-C", repo, "log", "-1", "--format=%(trailers:key=Ratchet-Bless,unfold)", headSHA).Output()
	if err != nil {
		return "", "", nil, fmt.Errorf("read commit trailers %s: %w", headSHA, err)
	}
	scanner := bufio.NewScanner(bytes.NewReader(rawTrailers))
	for scanner.Scan() {
		if line := strings.TrimSpace(scanner.Text()); line != "" {
			trailers = append(trailers, line)
		}
	}
	if err := scanner.Err(); err != nil {
		return "", "", nil, err
	}
	return headSHA, parentSHA, trailers, nil
}
