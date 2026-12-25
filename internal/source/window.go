package source

import (
	"bufio"
	"bytes"
	"os/exec"
	"strconv"
	"strings"
)

type WindowGitStats struct {
	Added             int
	Deleted           int
	FileGrowthCommits map[string]int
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
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) != 3 {
			continue
		}
		p := parts[2]
		if strings.Contains(p, " => ") {
			p = resolveRenamePath(p)
		}
		if shouldSkipPath(p, excludes) {
			continue
		}
		if _, ok := DetectLang(p); !ok || IsTestFile(p) {
			continue
		}
		a, errA := strconv.Atoi(parts[0])
		d, errD := strconv.Atoi(parts[1])
		if errA != nil || errD != nil {
			continue
		}
		stats.Added += a
		stats.Deleted += d
		if a > d && !seenInCommit[p] {
			seenInCommit[p] = true
			stats.FileGrowthCommits[p]++
		}
	}
	return stats, sc.Err()
}
