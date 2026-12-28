package source

import (
	"bufio"
	"bytes"
	"os/exec"
	"path"
	"sort"
	"strconv"
	"strings"
)

type FilePair struct {
	A string
	B string
}

type HistoryStats struct {
	Commits        int
	RecentCommits  int
	PriorCommits   int
	FileTouches    map[string]int
	RecentTouches  map[string]int
	PriorTouches   map[string]int
	PreRecentFiles map[string]bool
	CoChanges      map[FilePair]int
}

func newHistoryStats() HistoryStats {
	return HistoryStats{
		FileTouches:    map[string]int{},
		RecentTouches:  map[string]int{},
		PriorTouches:   map[string]int{},
		PreRecentFiles: map[string]bool{},
		CoChanges:      map[FilePair]int{},
	}
}

func ensureHistoryMaps(stats *HistoryStats) {
	if stats.FileTouches == nil {
		stats.FileTouches = map[string]int{}
	}
	if stats.RecentTouches == nil {
		stats.RecentTouches = map[string]int{}
	}
	if stats.PriorTouches == nil {
		stats.PriorTouches = map[string]int{}
	}
	if stats.PreRecentFiles == nil {
		stats.PreRecentFiles = map[string]bool{}
	}
	if stats.CoChanges == nil {
		stats.CoChanges = map[FilePair]int{}
	}
}

func isProdSourcePath(filePath string, excludes []string) bool {
	cleaned := path.Clean(strings.TrimRight(filePath, "\r"))
	if cleaned == "." || cleaned == "" || shouldSkipPath(cleaned, excludes) {
		return false
	}
	if _, known := DetectLang(cleaned); !known || IsTestFile(cleaned) {
		return false
	}
	return !IsGenerated(cleaned, nil)
}

type HistoryOpts struct {
	Repo           string
	Ref            string
	MaxCommits     int
	RecentN        int
	MaxCommitFiles int
	Exclude        []string
}

func LoadHistory(opts HistoryOpts) (HistoryStats, error) {
	stats := newHistoryStats()
	if opts.MaxCommits <= 0 {
		return stats, nil
	}
	out, err := exec.Command(
		"git", "-C", opts.Repo, "log", "--first-parent", "-m", "--first-parent",
		"-n", strconv.Itoa(opts.MaxCommits+1), "--name-only", "--format=COMMIT:%H", opts.Ref,
	).Output()
	if err != nil {
		return HistoryStats{}, err
	}

	type commitEntry struct {
		sha   string
		files map[string]bool
	}
	var commits []commitEntry
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if strings.HasPrefix(line, "COMMIT:") {
			commits = append(commits, commitEntry{
				sha:   strings.TrimPrefix(line, "COMMIT:"),
				files: map[string]bool{},
			})
			continue
		}
		if line == "" || len(commits) == 0 {
			continue
		}
		if isProdSourcePath(line, opts.Exclude) {
			commits[len(commits)-1].files[path.Clean(line)] = true
		}
	}
	if err := sc.Err(); err != nil {
		return HistoryStats{}, err
	}

	limit := min(len(commits), opts.MaxCommits)
	for i := 0; i < limit; i++ {
		recordHistoryCommit(&stats, commits[i].files, i < opts.RecentN, opts.MaxCommitFiles)
	}

	if opts.RecentN > 0 && len(commits) > opts.RecentN {
		treeFiles, err := loadTreeProdFiles(opts.Repo, commits[opts.RecentN].sha, opts.Exclude)
		if err != nil {
			return HistoryStats{}, err
		}
		stats.PreRecentFiles = treeFiles
	}
	return stats, nil
}

func loadTreeProdFiles(repo, ref string, excludes []string) (map[string]bool, error) {
	out, err := exec.Command("git", "-C", repo, "ls-tree", "-r", "--name-only", ref).Output()
	if err != nil {
		return nil, err
	}
	files := map[string]bool{}
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if isProdSourcePath(line, excludes) {
			files[path.Clean(line)] = true
		}
	}
	return files, sc.Err()
}

func AddVirtualCommit(stats *HistoryStats, files map[string]bool, maxCommitFiles int) {
	if len(files) == 0 {
		return
	}
	ensureHistoryMaps(stats)
	recordHistoryCommit(stats, files, true, maxCommitFiles)
}

func recordHistoryCommit(stats *HistoryStats, files map[string]bool, isRecent bool, maxCommitFiles int) {
	stats.Commits++
	if isRecent {
		stats.RecentCommits++
	} else {
		stats.PriorCommits++
	}
	if len(files) == 0 || (maxCommitFiles > 0 && len(files) > maxCommitFiles) {
		return
	}
	sorted := make([]string, 0, len(files))
	for file := range files {
		cleaned := path.Clean(file)
		stats.FileTouches[cleaned]++
		if isRecent {
			stats.RecentTouches[cleaned]++
		} else {
			stats.PriorTouches[cleaned]++
		}
		sorted = append(sorted, cleaned)
	}
	sort.Strings(sorted)
	for i := 0; i < len(sorted); i++ {
		for j := i + 1; j < len(sorted); j++ {
			stats.CoChanges[FilePair{A: sorted[i], B: sorted[j]}]++
		}
	}
}

func ChangedProdFiles(repo, baseRef, headRef string, excludes []string) (map[string]bool, error) {
	args := []string{"-C", repo, "diff", "--name-only", baseRef}
	if headRef != "" {
		args = append(args, headRef)
	}
	out, err := exec.Command("git", args...).Output()
	if err != nil {
		return nil, err
	}
	changed := map[string]bool{}
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if isProdSourcePath(line, excludes) {
			changed[path.Clean(line)] = true
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if headRef == "" {
		_, untracked, err := untrackedProdNumstat(repo, excludes)
		if err != nil {
			return nil, err
		}
		for _, file := range untracked {
			changed[file] = true
		}
	}
	return changed, nil
}
