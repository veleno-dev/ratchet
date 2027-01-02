package setup

import (
	"fmt"
	"path"
	"strings"
)

func renderRatchetYAML(info RepoInfo) string {
	var b strings.Builder
	b.WriteString("version: 1\n\ncaps:\n")
	if info.HasGo {
		b.WriteString("  cmd_loc: 1000\n  cmd_methods: 15\n")
	}
	b.WriteString("  god_methods: 30\n  god_files: 4\n  file_loc: 800\n")
	if info.HasJSXOrTSX || info.HasTS {
		b.WriteString("  file_loc_tsx: 250\n  file_loc_jsx: 250\n")
	}
	b.WriteString("  test_only_loc: 150\n  parallel_loc: 150\n\n")
	b.WriteString("slack:\n  file_loc: 50\n  cmd_loc: 60\n  god_methods: 3\n  freeze_loc: 15\n\n")
	b.WriteString("window:\n  commits: 15\n  max_added: 8000\n  min_del_pct: 10\n")
	return b.String()
}

func renderRatchetWorkflow(info RepoInfo, version string) string {
	branch := defaultBranchName(info)
	ref := "main"
	if version != "" && version != "dev" {
		ref = "v" + strings.TrimPrefix(version, "v")
	}
	dirLine := ""
	if info.TargetRel != "" && info.TargetRel != "." {
		dirLine = fmt.Sprintf("\n          dir: %s", info.TargetRel)
	}
	return fmt.Sprintf(ratchetWorkflowTmpl, branch, ref, dirLine, ref, dirLine)
}

const ratchetWorkflowTmpl = `name: Ratchet

on:
  push:
    branches: [%s]
  pull_request:

permissions:
  contents: read

concurrency:
  group: ratchet-${{ github.ref }}
  cancel-in-progress: true

jobs:
  ratchet:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0
          persist-credentials: false
      - name: Ratchet diff
        if: github.event_name == 'pull_request'
        uses: veleno-dev/ratchet@%s
        with:
          mode: diff
          format: github%s
      - name: Ratchet window
        if: github.event_name == 'push'
        uses: veleno-dev/ratchet@%s
        with:
          mode: window
          format: github%s
`

func renderLintWorkflow(info RepoInfo, selected map[string]bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "name: Lint\n\non:\n  push:\n    branches: [%s]\n  pull_request:\n\npermissions:\n  contents: read\n\njobs:\n", defaultBranchName(info))
	jobsWritten := writeSelectedLintJobs(&b, info, selected)
	if selected["gh-actionlint"] || jobsWritten == 0 {
		writeActionlintJob(&b)
	}
	return b.String()
}

func writeSelectedLintJobs(b *strings.Builder, info RepoInfo, selected map[string]bool) int {
	jobs := 0
	if selected["go-vet"] {
		writeGoVetJob(b, info)
		jobs++
	}
	if selected["golangci-lint"] {
		writeGolangciJob(b, info)
		jobs++
	}
	if tsTool, tsCmd := selectedTSTool(selected); tsTool != "" {
		writeTSLintJobs(b, info, tsTool, tsCmd)
		jobs++
	}
	if selected["py-ruff"] {
		writeRuffJob(b, info)
		jobs++
	}
	if selected["gd-gdlint"] {
		writeGDlintJob(b, info)
		jobs++
	}
	if selected["cpp-clang-tidy"] {
		writeClangTidyJob(b, info)
		jobs++
	}
	return jobs
}

func selectedTSTool(selected map[string]bool) (string, string) {
	switch {
	case selected["ts-eslint"]:
		return "eslint", "eslint ."
	case selected["ts-oxlint"]:
		return "oxlint", "oxlint ."
	case selected["ts-biome"]:
		return "biome", "biome check ."
	default:
		return "", ""
	}
}

func writeActionlintJob(b *strings.Builder) {
	b.WriteString("  actionlint:\n    runs-on: ubuntu-latest\n    steps:\n")
	b.WriteString("      - uses: actions/checkout@v4\n")
	b.WriteString("      - uses: actions/setup-go@v5\n        with:\n          go-version: \"1.24\"\n")
	b.WriteString("      - run: go run github.com/rhysd/actionlint/cmd/actionlint@latest\n")
}

func writeGoVetJob(b *strings.Builder, info RepoInfo) {
	goDir := repoWorkDir(info, info.GoModDir)
	b.WriteString("  go-vet:\n    runs-on: ubuntu-latest\n    steps:\n")
	b.WriteString("      - uses: actions/checkout@v4\n")
	writeGoSetupStep(b, info, goDir)
	if goDir != "." {
		fmt.Fprintf(b, "      - working-directory: %s\n        run: |\n          test -z \"$(gofmt -l .)\"\n          go vet ./...\n", goDir)
		return
	}
	b.WriteString("      - run: |\n          test -z \"$(gofmt -l .)\"\n          go vet ./...\n")
}

func writeGolangciJob(b *strings.Builder, info RepoInfo) {
	goDir := repoWorkDir(info, info.GoModDir)
	b.WriteString("  golangci-lint:\n    runs-on: ubuntu-latest\n    steps:\n")
	b.WriteString("      - uses: actions/checkout@v4\n        with:\n          fetch-depth: 0\n")
	writeGoSetupStep(b, info, goDir)
	b.WriteString("      - uses: golangci/golangci-lint-action@v7\n        with:\n          version: v2.1\n          only-new-issues: true\n")
	if goDir != "." {
		fmt.Fprintf(b, "          working-directory: %s\n", goDir)
	}
}

func writeGoSetupStep(b *strings.Builder, info RepoInfo, goDir string) {
	b.WriteString("      - uses: actions/setup-go@v5\n        with:\n")
	if info.GoModDir != "" && goDir != "." {
		fmt.Fprintf(b, "          go-version-file: %s/go.mod\n", goDir)
		return
	}
	if info.HasGo && info.GoModDir == "." && goDir == "." {
		b.WriteString("          go-version-file: go.mod\n")
		return
	}
	b.WriteString("          go-version: \"1.24\"\n")
}

func writeRuffJob(b *strings.Builder, info RepoInfo) {
	pyDir := repoWorkDir(info, info.PyProjectDir)
	b.WriteString("  ruff:\n    runs-on: ubuntu-latest\n    steps:\n")
	b.WriteString("      - uses: actions/checkout@v4\n")
	b.WriteString("      - uses: astral-sh/ruff-action@v3\n")
	if pyDir != "." {
		fmt.Fprintf(b, "        with:\n          src: %s\n", pyDir)
	}
}

func writeGDlintJob(b *strings.Builder, info RepoInfo) {
	gdDir := repoWorkDir(info, info.GDProjectDir)
	b.WriteString("  gdlint:\n    runs-on: ubuntu-latest\n    steps:\n")
	b.WriteString("      - uses: actions/checkout@v4\n")
	b.WriteString("      - uses: actions/setup-python@v5\n        with:\n          python-version: \"3.12\"\n")
	b.WriteString("      - run: pip install gdtoolkit\n")
	fmt.Fprintf(b, "      - run: gdlint %q\n", gdDir)
}

func writeClangTidyJob(b *strings.Builder, info RepoInfo) {
	cppDir := repoWorkDir(info, ".")
	b.WriteString("  clang-tidy:\n    runs-on: ubuntu-latest\n    steps:\n")
	b.WriteString("      - uses: actions/checkout@v4\n")
	b.WriteString("      - run: sudo apt-get update && sudo apt-get install -y clang-tidy\n")
	if cppDir != "." {
		fmt.Fprintf(b, "      - working-directory: %s\n        run: git ls-files -z '*.c' '*.cc' '*.cpp' '*.cxx' | xargs -0 -r clang-tidy\n", cppDir)
		return
	}
	b.WriteString("      - run: git ls-files -z '*.c' '*.cc' '*.cpp' '*.cxx' | xargs -0 -r clang-tidy\n")
}

func writeTSLintJobs(b *strings.Builder, info RepoInfo, tool, command string) {
	projects := info.TSProjects
	if len(projects) == 0 {
		projects = []TSProject{{Dir: ".", Manager: "npm", HasTS: info.HasTSCode}}
	}
	for i, proj := range projects {
		jobName := tool
		if len(projects) > 1 {
			jobName = fmt.Sprintf("%s-%d", tool, i+1)
		}
		workDir := repoWorkDir(info, proj.Dir)
		fmt.Fprintf(b, "  %s:\n    runs-on: ubuntu-latest\n", jobName)
		if workDir != "." {
			fmt.Fprintf(b, "    defaults:\n      run:\n        working-directory: %s\n", workDir)
		}
		b.WriteString("    steps:\n      - uses: actions/checkout@v4\n")
		writeTSManagerSetup(b, proj, workDir, command)
	}
}

func writeTSManagerSetup(b *strings.Builder, proj TSProject, workDir, command string) {
	switch proj.Manager {
	case "bun":
		b.WriteString("      - uses: oven-sh/setup-bun@v2\n")
		writeTSInstallRun(b, "bun install --frozen-lockfile", "bun install", proj.HasLockfile)
		fmt.Fprintf(b, "      - run: bunx %s\n", command)
	case "pnpm":
		b.WriteString("      - uses: pnpm/action-setup@v4\n")
		if workDir != "." || !proj.DeclaredManager {
			b.WriteString("        with:\n          version: 9\n")
		}
		b.WriteString("      - uses: actions/setup-node@v4\n        with:\n          node-version: \"22\"\n")
		writeTSInstallRun(b, "pnpm install --frozen-lockfile", "pnpm install", proj.HasLockfile)
		fmt.Fprintf(b, "      - run: pnpm exec %s\n", command)
	case "yarn":
		b.WriteString("      - uses: actions/setup-node@v4\n        with:\n          node-version: \"22\"\n")
		writeTSInstallRun(b, "yarn install --frozen-lockfile", "yarn install", proj.HasLockfile)
		fmt.Fprintf(b, "      - run: yarn %s\n", command)
	default:
		b.WriteString("      - uses: actions/setup-node@v4\n        with:\n          node-version: \"22\"\n")
		writeTSInstallRun(b, "npm ci", "npm install", proj.HasLockfile)
		fmt.Fprintf(b, "      - run: npx %s\n", command)
	}
}

func writeTSInstallRun(b *strings.Builder, frozenCmd, fallbackCmd string, hasLock bool) {
	if hasLock {
		fmt.Fprintf(b, "      - run: %s\n", frozenCmd)
		return
	}
	fmt.Fprintf(b, "      - run: %s\n", fallbackCmd)
}

func defaultBranchName(info RepoInfo) string {
	if info.DefaultBranch == "" {
		return "main"
	}
	return info.DefaultBranch
}

func repoWorkDir(info RepoInfo, subDir string) string {
	dir := subDir
	if dir == "" {
		dir = "."
	}
	if info.TargetRel == "" || info.TargetRel == "." {
		return dir
	}
	if dir == "." {
		return info.TargetRel
	}
	return path.Join(info.TargetRel, dir)
}

func renderGolangciYAML() string {
	return `version: "2"

linters:
  default: standard
  enable:
    - errcheck
    - govet
    - ineffassign
    - staticcheck
    - unused

formatters:
  enable:
    - gofmt
`
}

func renderESLintConfig(proj TSProject) string {
	var imports, blocks []string
	imports = append(imports, `import js from "@eslint/js";`)
	blocks = append(blocks, `  { ignores: ["dist/**", "build/**", "node_modules/**"] },`)
	blocks = append(blocks, `  js.configs.recommended,`)
	if proj.HasTS {
		imports = append(imports, `import tseslint from "typescript-eslint";`)
		blocks = append(blocks, `  ...tseslint.configs.recommended,`)
	}
	if proj.HasSolid {
		solidImport := `import solid from "eslint-plugin-solid/configs/recommended";`
		if proj.HasTS {
			solidImport = `import solid from "eslint-plugin-solid/configs/typescript";`
		}
		imports = append(imports, solidImport)
		blocks = append(blocks, `  { files: ["**/*.{ts,tsx,js,jsx}"], ...solid },`)
	}
	if proj.HasReact {
		imports = append(imports, `import reactHooks from "eslint-plugin-react-hooks";`)
		blocks = append(blocks, `  { files: ["**/*.{ts,tsx,js,jsx}"], plugins: { "react-hooks": reactHooks }, rules: reactHooks.configs.recommended.rules },`)
	}
	return strings.Join(imports, "\n") + "\n\nexport default [\n" + strings.Join(blocks, "\n") + "\n];\n"
}

func renderOxlintJSON() string {
	return `{
  "$schema": "./node_modules/oxlint/configuration_schema.json",
  "plugins": ["typescript", "unicorn", "oxc"],
  "categories": {
    "correctness": "error",
    "suspicious": "warn"
  },
  "ignorePatterns": ["dist/**", "build/**", "node_modules/**"]
}
`
}

func renderBiomeJSON() string {
	return `{
  "$schema": "https://biomejs.dev/schemas/1.9.4/schema.json",
  "files": {
    "ignore": ["dist/**", "build/**", "node_modules/**"]
  },
  "linter": {
    "enabled": true,
    "rules": {
      "recommended": true
    }
  },
  "formatter": {
    "enabled": true
  }
}
`
}

func renderRuffTOML() string {
	return `line-length = 100
extend-exclude = [".venv", "venv", "dist", "build"]

[lint]
select = ["E", "F", "I", "UP", "B"]
`
}

func renderGDlintRC() string {
	return `max-line-length: 100
disable:
  - max-public-methods
`
}

func renderClangTidy() string {
	return `Checks: >-
  -*,
  bugprone-*,
  clang-analyzer-*,
  modernize-*,
  performance-*,
  readability-*
WarningsAsErrors: ""
HeaderFilterRegex: ".*"
`
}
