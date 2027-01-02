package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type RepoItem struct {
	Name      string `json:"name"`
	Group     string `json:"group"`
	Path      string `json:"path"`
	HasConfig bool   `json:"has_config"`
}

type BrowseEntry struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	IsGit     bool   `json:"is_git"`
	HasConfig bool   `json:"has_config"`
}

type BrowseResponse struct {
	Current string        `json:"current"`
	Parent  string        `json:"parent,omitempty"`
	Entries []BrowseEntry `json:"entries"`
}

func resolveRequestDir(defaultDir, defaultCfg, rawDir string) (string, string, error) {
	trimmed := strings.TrimSpace(rawDir)
	realDefault, err := resolveRealDir(defaultDir)
	if err != nil {
		return "", "", err
	}
	if trimmed == "" {
		return realDefault, defaultCfg, nil
	}
	expanded := expandHomePath(trimmed)
	realTarget, err := resolveRealDir(expanded)
	if err != nil {
		return "", "", fmt.Errorf("invalid repository path %q: %w", rawDir, err)
	}
	if realTarget == realDefault {
		return realTarget, defaultCfg, nil
	}
	if !isAllowedRepoDir(realTarget, realDefault) {
		return "", "", fmt.Errorf("repository path must reside under home directory")
	}
	return realTarget, "", nil
}

func expandHomePath(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

func resolveRealDir(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(real)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("not a directory")
	}
	return real, nil
}

func isAllowedRepoDir(realTarget, realDefault string) bool {
	if pathWithin(realTarget, realDefault) {
		return true
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return false
	}
	realHome, err := filepath.EvalSymlinks(home)
	if err != nil {
		realHome = home
	}
	return pathWithin(realTarget, realHome)
}

func pathWithin(target, root string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	slash := filepath.ToSlash(rel)
	return slash == "." || (slash != ".." && !strings.HasPrefix(slash, "../") && !strings.HasPrefix(slash, "/"))
}

func discoverLocalRepos(defaultDir string) []RepoItem {
	seen := map[string]bool{}
	var items []RepoItem
	home, _ := os.UserHomeDir()
	add := func(dir string) {
		real, err := resolveRealDir(dir)
		if err != nil || seen[real] {
			return
		}
		seen[real] = true
		items = append(items, RepoItem{
			Name:      filepath.Base(real),
			Group:     repoGroupLabel(real, home),
			Path:      real,
			HasConfig: detectConfigFile(real, "") != "",
		})
	}
	if realDef, err := resolveRealDir(defaultDir); err == nil {
		add(realDef)
		scanGitRoots(filepath.Dir(realDef), 1, add)
	}
	if home != "" {
		for _, sub := range []string{"Orgs", "Projects", "Repos", "src", "code"} {
			root := filepath.Join(home, sub)
			if info, err := os.Stat(root); err == nil && info.IsDir() {
				scanGitRoots(root, 2, add)
			}
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Group != items[j].Group {
			return items[i].Group < items[j].Group
		}
		return items[i].Name < items[j].Name
	})
	return items
}

func scanGitRoots(dir string, depth int, add func(string)) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() || skipBrowseDirName(entry.Name()) {
			continue
		}
		child := filepath.Join(dir, entry.Name())
		if hasGitDir(child) {
			add(child)
			continue
		}
		if depth > 1 {
			scanGitRoots(child, depth-1, add)
		}
	}
}

func skipBrowseDirName(name string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	lower := strings.ToLower(name)
	switch lower {
	case "node_modules", "vendor", "worktrees", "tmp", "dist", "build":
		return true
	}
	return strings.Contains(lower, "-wt-") || strings.HasSuffix(lower, "-worktrees")
}

func hasGitDir(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil
}

func repoGroupLabel(realPath, home string) string {
	parent := filepath.Dir(realPath)
	if home != "" {
		if realHome, err := filepath.EvalSymlinks(home); err == nil {
			home = realHome
		}
		if rel, err := filepath.Rel(home, parent); err == nil && !strings.HasPrefix(rel, "..") {
			if rel == "." {
				return "~"
			}
			return filepath.ToSlash(rel)
		}
	}
	return filepath.Base(parent)
}

func browseDirectory(defaultDir, rawPath string) (BrowseResponse, error) {
	target := strings.TrimSpace(rawPath)
	if target == "" {
		if realDef, err := resolveRealDir(defaultDir); err == nil {
			target = filepath.Dir(realDef)
		} else {
			target = "~"
		}
	}
	realTarget, _, err := resolveRequestDir(defaultDir, "", target)
	if err != nil {
		return BrowseResponse{}, err
	}
	dirEntries, err := os.ReadDir(realTarget)
	if err != nil {
		return BrowseResponse{}, err
	}
	entries := make([]BrowseEntry, 0, len(dirEntries))
	for _, entry := range dirEntries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		child := filepath.Join(realTarget, entry.Name())
		entries = append(entries, BrowseEntry{
			Name:      entry.Name(),
			Path:      child,
			IsGit:     hasGitDir(child),
			HasConfig: detectConfigFile(child, "") != "",
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsGit != entries[j].IsGit {
			return entries[i].IsGit
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
	parent := ""
	candParent := filepath.Dir(realTarget)
	if candParent != realTarget {
		if _, _, err := resolveRequestDir(defaultDir, "", candParent); err == nil {
			parent = candParent
		}
	}
	return BrowseResponse{
		Current: realTarget,
		Parent:  parent,
		Entries: entries,
	}, nil
}
