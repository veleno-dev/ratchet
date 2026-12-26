package source

import (
	"bufio"
	"bytes"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type WindowGitStats struct {
	Added             int
	Deleted           int
	FileGrowthCommits map[string]int
}

// WindowSpan resolves (baseSHA, headSHA, commitCount) over --first-parent history from ref.
// For since>0, timestamps (%ct) are evaluated relative to ref's committer timestamp.
// If both commits>0 and since>0, the earlier base commit is chosen.
func WindowSpan(repo, ref string, commits int, since time.Duration) (baseSHA, headSHA string, count int, err error) {
	args := []string{"-C", repo, "log", "--first-parent", "--format=%H\t%ct"}
	if since <= 0 && commits > 0 {
		args = append(args, "-n", strconv.Itoa(commits+1))
	}
	args = append(args, ref)
	out, err := exec.Command("git", args...).Output()
	if err != nil {
		return "", "", 0, err
	}
	type entry struct {
		sha string
		ct  int64
	}
	var entries []entry
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		parts := strings.SplitN(strings.TrimRight(sc.Text(), "\r"), "\t", 2)
		if len(parts) != 2 {
			continue
		}
		ct, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil {
			continue
		}
		entries = append(entries, entry{sha: parts[0], ct: ct})
	}
	if err := sc.Err(); err != nil {
		return "", "", 0, err
	}
	if len(entries) == 0 {
		return "", "", 0, nil
	}
	headSHA = entries[0].sha
	if len(entries) < 2 {
		return headSHA, headSHA, 0, nil
	}

	baseIdx := 0
	if commits > 0 {
		ci := min(commits, len(entries)-1)
		if ci > baseIdx {
			baseIdx = ci
		}
	}
	if since > 0 {
		cutoff := entries[0].ct - int64(since/time.Second)
		ti := 0
		for i := 0; i < len(entries); i++ {
			if entries[i].ct >= cutoff {
				ti = i
			} else {
				break
			}
		}
		if ti+1 < len(entries) {
			ti++
		}
		if ti > baseIdx {
			baseIdx = ti
		}
	}
	return entries[baseIdx].sha, headSHA, baseIdx, nil
}

// WindowBaseIndex resolves the window base index inside an oldest-first CommitInfo slice.
// Returns (baseIdx, count) with baseIdx < headIdx when count > 0.
func WindowBaseIndex(commits []CommitInfo, headIdx, winCommits int, since time.Duration) (baseIdx, count int) {
	if headIdx <= 0 || headIdx >= len(commits) {
		return headIdx, 0
	}
	baseIdx = headIdx
	if winCommits > 0 {
		ci := max(0, headIdx-winCommits)
		if ci < baseIdx {
			baseIdx = ci
		}
	}
	if since > 0 {
		cutoff := commits[headIdx].Unix - int64(since/time.Second)
		ti := headIdx
		for i := headIdx; i >= 0; i-- {
			if commits[i].Unix >= cutoff {
				ti = i
			} else {
				break
			}
		}
		if ti > 0 {
			ti--
		}
		if ti < baseIdx {
			baseIdx = ti
		}
	}
	return baseIdx, headIdx - baseIdx
}

func parseNumstatLine(line string, excludes []string) (filePath string, added, deleted int, ok bool) {
	if line == "" {
		return "", 0, 0, false
	}
	parts := strings.SplitN(line, "\t", 3)
	if len(parts) != 3 {
		return "", 0, 0, false
	}
	filePath = parts[2]
	if strings.Contains(filePath, " => ") {
		filePath = resolveRenamePath(filePath)
	}
	if shouldSkipPath(filePath, excludes) {
		return "", 0, 0, false
	}
	if _, known := DetectLang(filePath); !known || IsTestFile(filePath) {
		return "", 0, 0, false
	}
	added, errA := strconv.Atoi(parts[0])
	deleted, errD := strconv.Atoi(parts[1])
	if errA != nil || errD != nil {
		return "", 0, 0, false
	}
	return filePath, added, deleted, true
}

// DiffWorktreeNumstat diffs baseRef against headRef (or the working tree when headRef is empty).
func DiffWorktreeNumstat(repo, baseRef, headRef string, excludes []string) (added, deleted int, grownFiles map[string]bool, err error) {
	args := []string{"-C", repo, "diff", "--numstat", baseRef}
	if headRef != "" {
		args = append(args, headRef)
	}
	out, err := exec.Command("git", args...).Output()
	if err != nil {
		return 0, 0, nil, err
	}
	grownFiles = map[string]bool{}
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		filePath, fileAdded, fileDeleted, ok := parseNumstatLine(strings.TrimRight(sc.Text(), "\r"), excludes)
		if !ok {
			continue
		}
		added += fileAdded
		deleted += fileDeleted
		if fileAdded > fileDeleted {
			grownFiles[filePath] = true
		}
	}
	if headRef == "" {
		untrackedAdded, untrackedFiles, err := untrackedProdNumstat(repo, excludes)
		if err != nil {
			return 0, 0, nil, err
		}
		added += untrackedAdded
		for _, filePath := range untrackedFiles {
			grownFiles[filePath] = true
		}
	}
	return added, deleted, grownFiles, sc.Err()
}

func untrackedProdNumstat(repo string, excludes []string) (added int, files []string, err error) {
	out, err := exec.Command("git", "-C", repo, "ls-files", "-z", "--others", "--exclude-standard").Output()
	if err != nil {
		return 0, nil, err
	}
	for _, entry := range bytes.Split(out, []byte{0}) {
		if len(entry) == 0 {
			continue
		}
		rel := path.Clean(string(entry))
		if shouldSkipPath(rel, excludes) {
			continue
		}
		if _, known := DetectLang(rel); !known || IsTestFile(rel) {
			continue
		}
		full := filepath.Join(repo, filepath.FromSlash(rel))
		info, err := os.Stat(full)
		if err != nil || info.IsDir() {
			continue
		}
		data, err := os.ReadFile(full)
		if err != nil {
			return 0, nil, err
		}
		if IsGenerated(rel, data) {
			continue
		}
		lines := CountLines(data)
		added += lines
		if lines > 0 {
			files = append(files, rel)
		}
	}
	return added, files, nil
}

// WindowNumstat scans first-parent commit numstats in (baseRef..headRef] in one git call.
func WindowNumstat(repo, baseRef, headRef string, excludes []string) (WindowGitStats, error) {
	out, err := exec.Command(
		"git", "-C", repo, "log", "--first-parent", "-m", "--first-parent",
		"--numstat", "--format=COMMIT:%H", baseRef+".."+headRef,
	).Output()
	if err != nil {
		return WindowGitStats{}, err
	}
	stats := WindowGitStats{FileGrowthCommits: map[string]int{}}
	sc := bufio.NewScanner(bytes.NewReader(out))
	buf := make([]byte, 0, 64*1024)
	sc.Buffer(buf, 1024*1024)

	seenInCommit := map[string]bool{}
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if strings.HasPrefix(line, "COMMIT:") {
			clear(seenInCommit)
			continue
		}
		filePath, fileAdded, fileDeleted, ok := parseNumstatLine(line, excludes)
		if !ok {
			continue
		}
		stats.Added += fileAdded
		stats.Deleted += fileDeleted
		if fileAdded > fileDeleted && !seenInCommit[filePath] {
			seenInCommit[filePath] = true
			stats.FileGrowthCommits[filePath]++
		}
	}
	return stats, sc.Err()
}
