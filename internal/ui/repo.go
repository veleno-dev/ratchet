package ui

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const maxSnippetFileBytes = 2 * 1024 * 1024

type RepoMeta struct {
	Name        string   `json:"name"`
	Path        string   `json:"path"`
	IsGit       bool     `json:"is_git"`
	Branch      string   `json:"branch,omitempty"`
	HeadSHA     string   `json:"head_sha,omitempty"`
	DirtyCount  int      `json:"dirty_count"`
	DefaultBase string   `json:"default_base,omitempty"`
	Refs        []string `json:"refs,omitempty"`
	ConfigFile  string   `json:"config_file,omitempty"`
	Version     string   `json:"version"`
}

type CodeLine struct {
	Number int    `json:"number"`
	Text   string `json:"text"`
	Focus  bool   `json:"focus,omitempty"`
}

type FileSnippet struct {
	Path       string     `json:"path"`
	TotalLines int        `json:"total_lines"`
	StartLine  int        `json:"start_line"`
	EndLine    int        `json:"end_line"`
	FocusLine  int        `json:"focus_line,omitempty"`
	Lines      []CodeLine `json:"lines"`
}

func validateGitRef(ref string) (string, error) {
	trimmed := strings.TrimSpace(ref)
	if trimmed == "" {
		return "", nil
	}
	if strings.HasPrefix(trimmed, "-") || strings.ContainsAny(trimmed, " \t\r\n") {
		return "", fmt.Errorf("invalid git ref %q", ref)
	}
	return trimmed, nil
}

func detectRepoMeta(dir, explicitConfig, version string) RepoMeta {
	absPath, err := filepath.Abs(dir)
	if err != nil {
		absPath = dir
	}
	meta := RepoMeta{
		Name:       filepath.Base(absPath),
		Path:       absPath,
		ConfigFile: detectConfigFile(absPath, explicitConfig),
		Version:    version,
	}
	if _, err := gitOutput(absPath, "rev-parse", "--git-dir"); err != nil {
		return meta
	}
	meta.IsGit = true
	meta.Branch = detectBranch(absPath)
	if sha, err := gitOutput(absPath, "rev-parse", "--short", "HEAD"); err == nil {
		meta.HeadSHA = sha
	}
	if statusOut, err := gitOutput(absPath, "status", "--porcelain"); err == nil && statusOut != "" {
		meta.DirtyCount = len(strings.Split(statusOut, "\n"))
	}
	meta.Refs = listGitRefs(absPath)
	meta.DefaultBase = pickDefaultBase(meta.Branch, meta.Refs)
	return meta
}

func detectConfigFile(absPath, explicit string) string {
	if explicit != "" {
		return explicit
	}
	for _, name := range []string{"ratchet.yaml", "ratchet.yml", "ratchet.json"} {
		candidate := filepath.Join(absPath, name)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return name
		}
	}
	return ""
}

func detectBranch(dir string) string {
	branch, err := gitOutput(dir, "symbolic-ref", "--short", "HEAD")
	if err == nil && branch != "" {
		return branch
	}
	return "detached"
}

func listGitRefs(dir string) []string {
	out, err := gitOutput(dir, "for-each-ref", "--sort=-committerdate", "--format=%(refname:short)", "refs/heads", "refs/remotes/origin")
	if err != nil || out == "" {
		return nil
	}
	seen := map[string]bool{}
	refs := make([]string, 0, 16)
	for _, line := range strings.Split(out, "\n") {
		ref := strings.TrimSpace(line)
		if ref == "" || ref == "origin" || ref == "origin/HEAD" || seen[ref] {
			continue
		}
		seen[ref] = true
		refs = append(refs, ref)
		if len(refs) >= 24 {
			break
		}
	}
	if _, err := gitOutput(dir, "rev-parse", "--verify", "HEAD~1"); err == nil {
		refs = append(refs, "HEAD~1")
	}
	return refs
}

func pickDefaultBase(branch string, refs []string) string {
	refSet := make(map[string]bool, len(refs))
	for _, ref := range refs {
		refSet[ref] = true
	}
	for _, candidate := range []string{"origin/main", "origin/current", "origin/master", "main", "current", "master"} {
		if candidate != branch && refSet[candidate] {
			return candidate
		}
	}
	if refSet["HEAD~1"] {
		return "HEAD~1"
	}
	if len(refs) > 0 {
		return refs[0]
	}
	return "HEAD"
}

func gitOutput(dir string, args ...string) (string, error) {
	fullArgs := append([]string{"-C", dir}, args...)
	out, err := exec.Command("git", fullArgs...).Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func readFileSnippet(repoDir, relPath string, focusLine, contextLines int) (FileSnippet, error) {
	cleanRel := filepath.ToSlash(filepath.Clean(strings.TrimSpace(relPath)))
	if cleanRel == "" || cleanRel == "." || strings.HasPrefix(cleanRel, "/") || strings.HasPrefix(cleanRel, "..") || strings.Contains(cleanRel, "/../") {
		return FileSnippet{}, fmt.Errorf("invalid file path %q", relPath)
	}
	if cleanRel == ".git" || strings.HasPrefix(cleanRel, ".git/") {
		return FileSnippet{}, fmt.Errorf("git internals are not readable")
	}
	absFile, err := resolveContainedFile(repoDir, cleanRel)
	if err != nil {
		return FileSnippet{}, err
	}
	raw, err := readCappedFile(absFile, maxSnippetFileBytes)
	if err != nil {
		return FileSnippet{}, err
	}
	lines := splitLines(raw)
	total := len(lines)
	start, end := clampSnippetRange(total, focusLine, contextLines)
	excerpt := make([]CodeLine, 0, end-start+1)
	for num := start; num <= end; num++ {
		excerpt = append(excerpt, CodeLine{
			Number: num,
			Text:   lines[num-1],
			Focus:  focusLine > 0 && num == focusLine,
		})
	}
	return FileSnippet{
		Path:       cleanRel,
		TotalLines: total,
		StartLine:  start,
		EndLine:    end,
		FocusLine:  focusLine,
		Lines:      excerpt,
	}, nil
}

func resolveContainedFile(repoDir, cleanRel string) (string, error) {
	absRoot, err := filepath.Abs(repoDir)
	if err != nil {
		return "", err
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", err
	}
	candidate := filepath.Join(realRoot, filepath.FromSlash(cleanRel))
	realFile, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", err
	}
	relResolved, err := filepath.Rel(realRoot, realFile)
	if err != nil {
		return "", err
	}
	relSlash := filepath.ToSlash(relResolved)
	if relSlash == ".." || strings.HasPrefix(relSlash, "../") || strings.HasPrefix(relSlash, "/") {
		return "", fmt.Errorf("path escapes repository root")
	}
	if relSlash == ".git" || strings.HasPrefix(relSlash, ".git/") {
		return "", fmt.Errorf("git internals are not readable")
	}
	return realFile, nil
}

func readCappedFile(path string, maxBytes int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("path is not a regular file")
	}
	if info.Size() > maxBytes {
		return nil, fmt.Errorf("file exceeds %d byte preview limit", maxBytes)
	}
	raw, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > maxBytes {
		return nil, fmt.Errorf("file exceeds %d byte preview limit", maxBytes)
	}
	return raw, nil
}

func splitLines(raw []byte) []string {
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	lines := make([]string, 0, 128)
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	return lines
}

func clampSnippetRange(total, focusLine, contextLines int) (int, int) {
	if total == 0 {
		return 1, 0
	}
	if contextLines <= 0 {
		contextLines = 18
	}
	if focusLine <= 0 {
		return 1, min(total, contextLines*2)
	}
	return max(1, focusLine-contextLines), min(total, focusLine+contextLines)
}
