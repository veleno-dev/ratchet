package setup

import (
	"fmt"
	"path"
	"strings"
)

type Option struct {
	ID             string
	Description    string
	Files          []string
	Detected       bool
	Enabled        bool
	CIOnly         bool
	ExclusiveGroup string
}

type PlannedFile struct {
	Path     string
	Content  string
	SourceID string
}

func Catalog(info RepoInfo) []Option {
	hasAny := info.HasAnyLangOrWorkflow()
	return append(coreOptions(info, hasAny), linterOptions(info, hasAny)...)
}

func coreOptions(info RepoInfo, hasAny bool) []Option {
	return []Option{
		{ID: "ratchet", Description: "Architectural bloat and quality rules", Files: []string{targetJoin(info, "ratchet.yaml")}, Detected: hasAny, Enabled: hasAny},
		{ID: "ratchet-ci", Description: "PR diff and window workflow", Files: []string{".github/workflows/ratchet.yml"}, Detected: hasAny, Enabled: hasAny},
		{ID: "lint-ci", Description: "CI jobs for selected linters", Files: []string{".github/workflows/lint.yml"}, Detected: hasAny, Enabled: hasAny},
	}
}

func linterOptions(info RepoInfo, hasAny bool) []Option {
	return []Option{
		{ID: "go-vet", Description: "gofmt + go vet (CI job)", Detected: info.HasGo, Enabled: info.HasGo, CIOnly: true},
		{ID: "golangci-lint", Description: "golangci-lint v2 (diff-only in CI)", Files: []string{targetSubJoin(info, info.GoModDir, ".golangci.yml")}, Detected: info.HasGo, Enabled: false},
		{ID: "ts-eslint", Description: "ESLint flat config", Files: tsConfigPaths(info, "eslint.config.js"), Detected: info.HasTS, Enabled: info.HasTS, ExclusiveGroup: "ts-linter"},
		{ID: "ts-oxlint", Description: "Oxlint config (replaces eslint)", Files: tsConfigPaths(info, ".oxlintrc.json"), Detected: info.HasTS, Enabled: false, ExclusiveGroup: "ts-linter"},
		{ID: "ts-biome", Description: "Biome lint + format (replaces eslint)", Files: tsConfigPaths(info, "biome.json"), Detected: info.HasTS, Enabled: false, ExclusiveGroup: "ts-linter"},
		{ID: "py-ruff", Description: "Ruff linter for Python", Files: []string{targetSubJoin(info, info.PyProjectDir, "ruff.toml")}, Detected: info.HasPython, Enabled: info.HasPython},
		{ID: "gd-gdlint", Description: "GDScript linter config", Files: []string{targetSubJoin(info, info.GDProjectDir, ".gdlintrc")}, Detected: info.HasGDScript, Enabled: info.HasGDScript},
		{ID: "cpp-clang-tidy", Description: "C/C++ clang-tidy checks", Files: []string{targetJoin(info, ".clang-tidy")}, Detected: info.HasCPP, Enabled: info.HasCPP},
		{ID: "gh-actionlint", Description: "Validate GitHub Actions (CI job)", Detected: info.HasWorkflows || hasAny, Enabled: info.HasWorkflows || hasAny, CIOnly: true},
	}
}

func SelectByIDs(opts []Option, ids []string) ([]Option, error) {
	result := make([]Option, len(opts))
	copy(result, opts)
	indexByID := make(map[string]int, len(result))
	for i := range result {
		result[i].Enabled = false
		indexByID[result[i].ID] = i
	}
	for _, rawID := range ids {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		idx, ok := indexByID[id]
		if !ok {
			return nil, fmt.Errorf("unknown setup option %q", id)
		}
		enableOption(result, idx)
	}
	return result, nil
}

func ToggleOption(opts []Option, idx int) ([]Option, error) {
	if idx < 0 || idx >= len(opts) {
		return nil, fmt.Errorf("option index %d out of range", idx)
	}
	result := make([]Option, len(opts))
	copy(result, opts)
	if result[idx].Enabled {
		result[idx].Enabled = false
		return result, nil
	}
	enableOption(result, idx)
	return result, nil
}

func enableOption(opts []Option, idx int) {
	group := opts[idx].ExclusiveGroup
	if group != "" {
		for i := range opts {
			if opts[i].ExclusiveGroup == group {
				opts[i].Enabled = false
			}
		}
	}
	opts[idx].Enabled = true
	if opts[idx].CIOnly {
		for i := range opts {
			if opts[i].ID == "lint-ci" {
				opts[i].Enabled = true
				break
			}
		}
	}
}

func Plan(info RepoInfo, opts []Option) []PlannedFile {
	return buildPlan(info, opts, "")
}

func buildPlan(info RepoInfo, opts []Option, version string) []PlannedFile {
	selected := selectedMap(opts)
	var files []PlannedFile
	for _, opt := range opts {
		if !opt.Enabled {
			continue
		}
		files = appendOptionFiles(files, info, opt, selected, version)
	}
	return files
}

func appendOptionFiles(dst []PlannedFile, info RepoInfo, opt Option, selected map[string]bool, version string) []PlannedFile {
	add := func(rel, content string) []PlannedFile {
		return append(dst, PlannedFile{Path: rel, Content: content, SourceID: opt.ID})
	}
	switch opt.ID {
	case "ratchet":
		return add(targetJoin(info, "ratchet.yaml"), renderRatchetYAML(info))
	case "ratchet-ci":
		return add(".github/workflows/ratchet.yml", renderRatchetWorkflow(info, version))
	case "lint-ci":
		return add(".github/workflows/lint.yml", renderLintWorkflow(info, selected))
	case "golangci-lint":
		return add(targetSubJoin(info, info.GoModDir, ".golangci.yml"), renderGolangciYAML())
	case "ts-eslint":
		return appendTSFiles(dst, info, "eslint.config.js", opt.ID, renderESLintConfig)
	case "ts-oxlint":
		return appendTSFiles(dst, info, ".oxlintrc.json", opt.ID, func(TSProject) string { return renderOxlintJSON() })
	case "ts-biome":
		return appendTSFiles(dst, info, "biome.json", opt.ID, func(TSProject) string { return renderBiomeJSON() })
	case "py-ruff":
		return add(targetSubJoin(info, info.PyProjectDir, "ruff.toml"), renderRuffTOML())
	case "gd-gdlint":
		return add(targetSubJoin(info, info.GDProjectDir, ".gdlintrc"), renderGDlintRC())
	case "cpp-clang-tidy":
		return add(targetJoin(info, ".clang-tidy"), renderClangTidy())
	default:
		return dst
	}
}

func appendTSFiles(dst []PlannedFile, info RepoInfo, filename, sourceID string, render func(TSProject) string) []PlannedFile {
	projects := info.TSProjects
	if len(projects) == 0 {
		projects = []TSProject{{Dir: ".", Manager: "npm", HasTS: info.HasTSCode}}
	}
	for _, proj := range projects {
		dst = append(dst, PlannedFile{
			Path:     targetSubJoin(info, proj.Dir, filename),
			Content:  render(proj),
			SourceID: sourceID,
		})
	}
	return dst
}

func tsConfigPaths(info RepoInfo, filename string) []string {
	if len(info.TSProjects) == 0 {
		return []string{targetJoin(info, filename)}
	}
	paths := make([]string, 0, len(info.TSProjects))
	for _, proj := range info.TSProjects {
		paths = append(paths, targetSubJoin(info, proj.Dir, filename))
	}
	return paths
}

func targetJoin(info RepoInfo, name string) string {
	if info.TargetRel == "" || info.TargetRel == "." {
		return name
	}
	return path.Join(info.TargetRel, name)
}

func targetSubJoin(info RepoInfo, subDir, name string) string {
	rel := name
	if subDir != "" && subDir != "." {
		rel = path.Join(subDir, name)
	}
	return targetJoin(info, rel)
}

func selectedMap(opts []Option) map[string]bool {
	selected := make(map[string]bool, len(opts))
	for _, opt := range opts {
		if opt.Enabled {
			selected[opt.ID] = true
		}
	}
	return selected
}
