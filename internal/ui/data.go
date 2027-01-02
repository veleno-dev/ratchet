package ui

import (
	"fmt"
	"sort"

	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
	"github.com/veleno-dev/ratchet/internal/rules"
	"github.com/veleno-dev/ratchet/internal/run"
)

type DirStat struct {
	Dir string `json:"dir"`
	LOC int    `json:"loc"`
	Pct int    `json:"pct"`
}

type LangStat struct {
	Lang model.Lang `json:"lang"`
	LOC  int        `json:"loc"`
	Pct  int        `json:"pct"`
}

type FileEntry struct {
	Path string `json:"path"`
	LOC  int    `json:"loc"`
	Cap  int    `json:"cap"`
	Over bool   `json:"over"`
}

type RuleCount struct {
	Rule     string `json:"rule"`
	Errors   int    `json:"errors"`
	Warnings int    `json:"warnings"`
	Total    int    `json:"total"`
}

type OverviewResponse struct {
	Meta         RepoMeta           `json:"meta"`
	Pass         bool               `json:"pass"`
	Errors       int                `json:"errors"`
	Warnings     int                `json:"warnings"`
	Report       model.Report       `json:"report"`
	Violations   []model.Violation  `json:"violations"`
	Languages    []LangStat         `json:"languages"`
	TopDirs      []DirStat          `json:"top_dirs"`
	TopFiles     []FileEntry        `json:"top_files"`
	TopComplex   []model.FuncMetric `json:"top_complex"`
	RuleCounts   []RuleCount        `json:"rule_counts"`
	Caps         config.Caps        `json:"caps"`
	QualityRules int                `json:"quality_rules"`
}

type RuleInfo struct {
	ID          string `json:"id"`
	Category    string `json:"category"`
	Scope       string `json:"scope"`
	DefaultMode string `json:"default_mode"`
	ActiveMode  string `json:"active_mode"`
	Summary     string `json:"summary"`
	Threshold   string `json:"threshold,omitempty"`
}

type RulesResponse struct {
	Meta   RepoMeta      `json:"meta"`
	Rules  []RuleInfo    `json:"rules"`
	Config config.Config `json:"config"`
	Digest string        `json:"digest"`
}

func buildOverview(dir, configPath, ref, version string) (OverviewResponse, error) {
	scanRes, err := run.EvalScan(run.ScanOpts{
		Dir:    dir,
		Ref:    ref,
		Config: configPath,
	})
	if err != nil {
		return OverviewResponse{}, err
	}
	errCount, warnCount := model.CountBySeverity(scanRes.Violations)
	meta := detectRepoMeta(dir, configPath, version)
	return OverviewResponse{
		Meta:         meta,
		Pass:         !model.ShouldFail(scanRes.Violations, false),
		Errors:       errCount,
		Warnings:     warnCount,
		Report:       scanRes.Report,
		Violations:   scanRes.Violations,
		Languages:    buildLangStats(scanRes.Report),
		TopDirs:      buildDirStats(scanRes.Report),
		TopFiles:     buildTopFiles(scanRes.Report, scanRes.Config),
		TopComplex:   buildTopComplex(scanRes.Report),
		RuleCounts:   buildRuleCounts(scanRes.Violations),
		Caps:         scanRes.Config.Caps,
		QualityRules: len(rules.Load().Rules) + len(coreRuleCatalog(scanRes.Config)),
	}, nil
}

func buildLangStats(rep model.Report) []LangStat {
	out := make([]LangStat, 0, len(rep.ProdLOCByLang))
	for lang, loc := range rep.ProdLOCByLang {
		if loc <= 0 {
			continue
		}
		pct := 0
		if rep.ProdLOC > 0 {
			pct = (loc * 100) / rep.ProdLOC
		}
		out = append(out, LangStat{Lang: lang, LOC: loc, Pct: pct})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].LOC != out[j].LOC {
			return out[i].LOC > out[j].LOC
		}
		return out[i].Lang < out[j].Lang
	})
	return out
}

func buildDirStats(rep model.Report) []DirStat {
	out := make([]DirStat, 0, len(rep.DirLOC))
	for dir, loc := range rep.DirLOC {
		if loc <= 0 {
			continue
		}
		pct := 0
		if rep.ProdLOC > 0 {
			pct = (loc * 100) / rep.ProdLOC
		}
		out = append(out, DirStat{Dir: dir, LOC: loc, Pct: pct})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].LOC != out[j].LOC {
			return out[i].LOC > out[j].LOC
		}
		return out[i].Dir < out[j].Dir
	})
	if len(out) > 20 {
		return out[:20]
	}
	return out
}

func buildTopFiles(rep model.Report, cfg config.Config) []FileEntry {
	out := make([]FileEntry, 0, len(rep.FileLOC))
	for filePath, loc := range rep.FileLOC {
		fileCap := cfg.Caps.FileLOCFor(filePath)
		out = append(out, FileEntry{
			Path: filePath,
			LOC:  loc,
			Cap:  fileCap,
			Over: fileCap > 0 && loc > fileCap,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].LOC != out[j].LOC {
			return out[i].LOC > out[j].LOC
		}
		return out[i].Path < out[j].Path
	})
	if len(out) > 15 {
		return out[:15]
	}
	return out
}

func buildTopComplex(rep model.Report) []model.FuncMetric {
	out := make([]model.FuncMetric, 0, len(rep.FuncMetrics))
	for _, metric := range rep.FuncMetrics {
		if metric.IsTest {
			continue
		}
		out = append(out, metric)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Cognitive != out[j].Cognitive {
			return out[i].Cognitive > out[j].Cognitive
		}
		if out[i].LOC != out[j].LOC {
			return out[i].LOC > out[j].LOC
		}
		return out[i].Key < out[j].Key
	})
	if len(out) > 15 {
		return out[:15]
	}
	return out
}

func buildRuleCounts(viols []model.Violation) []RuleCount {
	byRule := map[string]*RuleCount{}
	for _, v := range viols {
		entry := byRule[v.Rule]
		if entry == nil {
			entry = &RuleCount{Rule: v.Rule}
			byRule[v.Rule] = entry
		}
		if v.IsWarning() {
			entry.Warnings++
		} else {
			entry.Errors++
		}
		entry.Total++
	}
	out := make([]RuleCount, 0, len(byRule))
	for _, entry := range byRule {
		out = append(out, *entry)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Errors != out[j].Errors {
			return out[i].Errors > out[j].Errors
		}
		if out[i].Total != out[j].Total {
			return out[i].Total > out[j].Total
		}
		return out[i].Rule < out[j].Rule
	})
	return out
}

func buildRulesResponse(dir, configPath, version string) (RulesResponse, error) {
	cfg, err := config.Load(dir, configPath)
	if err != nil {
		return RulesResponse{}, err
	}
	cat := rules.Load()
	core := coreRuleCatalog(cfg)
	list := make([]RuleInfo, 0, len(cat.Rules)+len(core))
	list = append(list, core...)
	thresholds := qualityThresholds(cfg.Quality)
	for _, rule := range cat.Rules {
		list = append(list, RuleInfo{
			ID:          rule.ID,
			Category:    "quality",
			Scope:       rule.Scope,
			DefaultMode: rule.DefaultMode,
			ActiveMode:  cfg.Quality.RuleMode(rule.ID),
			Summary:     rule.Summary,
			Threshold:   thresholds[rule.ID],
		})
	}
	return RulesResponse{
		Meta:   detectRepoMeta(dir, configPath, version),
		Rules:  list,
		Config: cfg,
		Digest: run.RenderContractDigest(cfg),
	}, nil
}

func coreRuleCatalog(cfg config.Config) []RuleInfo {
	return []RuleInfo{
		{ID: "cmd-loc", Category: "structural", Scope: "go", DefaultMode: "error", ActiveMode: "error", Summary: "cmd/* binary production LOC cap", Threshold: fmt.Sprintf("<= %d LOC", cfg.Caps.CmdLOC)},
		{ID: "file-loc", Category: "structural", Scope: "universal", DefaultMode: "error", ActiveMode: "error", Summary: "Single production file LOC cap", Threshold: fmt.Sprintf("<= %d LOC", cfg.Caps.FileLOC)},
		{ID: "god-type", Category: "structural", Scope: "universal", DefaultMode: "error", ActiveMode: "error", Summary: "Type method and file sprawl cap", Threshold: fmt.Sprintf("<= %d methods / %d files", cfg.Caps.GodMethods, cfg.Caps.GodFiles)},
		{ID: "test-only-prod", Category: "structural", Scope: "universal", DefaultMode: "error", ActiveMode: "error", Summary: "Non-test type referenced only by tests", Threshold: fmt.Sprintf(">= %d LOC", cfg.Caps.TestOnlyLOC)},
		{ID: "parallel-impl", Category: "structural", Scope: "universal", DefaultMode: "error", ActiveMode: "error", Summary: "Sibling duplicate implementations sharing methods", Threshold: fmt.Sprintf(">= %d LOC", cfg.Caps.ParallelLOC)},
		{ID: "unwired-pkg", Category: "structural", Scope: "go", DefaultMode: "error", ActiveMode: "error", Summary: "internal/* package unreachable from any main binary"},
		{ID: "freeze", Category: "contract", Scope: "universal", DefaultMode: "error", ActiveMode: "error", Summary: "No production LOC growth under frozen legacy prefixes", Threshold: fmt.Sprintf("%d prefix(es)", len(cfg.Freeze))},
		{ID: "protect", Category: "contract", Scope: "universal", DefaultMode: "error", ActiveMode: "error", Summary: "Strict file allowlist, count, and LOC caps on protected paths", Threshold: fmt.Sprintf("%d scope(s)", len(cfg.Protect))},
		{ID: "forbid-import", Category: "contract", Scope: "universal", DefaultMode: "error", ActiveMode: "error", Summary: "Blocked dependency edges between path globs", Threshold: fmt.Sprintf("%d rule(s)", len(cfg.ForbidImports))},
		{ID: "append-only", Category: "contract", Scope: "universal", DefaultMode: "error", ActiveMode: "error", Summary: "Existing bytes under append-only paths cannot be altered", Threshold: fmt.Sprintf("%d path(s)", len(cfg.AppendOnly))},
		{ID: "must-be-in-sync", Category: "contract", Scope: "universal", DefaultMode: "warn", ActiveMode: "warn", Summary: "Files in a sync group must change together", Threshold: fmt.Sprintf("%d group(s)", len(cfg.MustBeInSync))},
		{ID: "changed-with", Category: "contract", Scope: "universal", DefaultMode: "warn", ActiveMode: "warn", Summary: "Changing a watched path requires updating its peer path", Threshold: fmt.Sprintf("%d rule(s)", len(cfg.ChangedWith))},
		{ID: "contract-digest", Category: "contract", Scope: "universal", DefaultMode: "warn", ActiveMode: "warn", Summary: "Contract block in AGENTS.md stays synced with ratchet.yaml"},
		{ID: "window-bloat-budget", Category: "window", Scope: "universal", DefaultMode: "error", ActiveMode: "error", Summary: "Cumulative added LOC with low deletion ratio across window", Threshold: fmt.Sprintf("+%d LOC / <%d%% del", cfg.Window.MaxAdded, cfg.Window.MinDelPct)},
		{ID: "window-file-creep", Category: "window", Scope: "universal", DefaultMode: "error", ActiveMode: "error", Summary: "Over-cap file growing across multiple commits in window", Threshold: fmt.Sprintf("+%d LOC / %d commits", cfg.Window.FileGrowth, cfg.Window.ChurnCommits)},
		{ID: "window-dir-fanout", Category: "window", Scope: "universal", DefaultMode: "error", ActiveMode: "error", Summary: "Excessive new directories added with zero deletions", Threshold: fmt.Sprintf(">= %d new dirs", cfg.Window.MaxNewDirs)},
	}
}

func qualityThresholds(q config.Quality) map[string]string {
	return map[string]string{
		"func-complexity":     fmt.Sprintf("<= %d cognitive", q.MaxCognitive),
		"func-params":         fmt.Sprintf("<= %d params", q.MaxParams),
		"func-tail":           fmt.Sprintf("<= %d LOC new", q.NewFuncLOC),
		"ast-clone":           fmt.Sprintf(">= %d AST nodes", q.CloneMinTokens),
		"near-duplicate":      fmt.Sprintf(">= %d%% (%d lines)", q.NearDupPct, q.NearDupMinLines),
		"pkg-hub":             fmt.Sprintf("in>=%d out>=%d", q.HubMinFanIn, q.HubMinFanOut),
		"pkg-island":          fmt.Sprintf(">= %d files", q.IslandMinFiles),
		"file-import-weight":  fmt.Sprintf("<= %d symbols", q.MaxFileImportSyms),
		"test-name":           fmt.Sprintf("<= %d chars / %d words", q.MaxTestChars, q.MaxTestWords),
		"tsx-component-loc":   fmt.Sprintf("<= %d LOC", q.MaxComponentLOC),
		"ts-callback-depth":   fmt.Sprintf("< %d depth", q.MaxCallbackDepth),
		"ts-export-sprawl":    fmt.Sprintf("<= %d exports", q.MaxTSExports),
		"py-top-level-sprawl": fmt.Sprintf("<= %d stmts", q.MaxPyTopLevel),
		"churn-hotspot":       fmt.Sprintf("%d touches / cog>=%d", q.HotspotMinChurn, q.HotspotMinCognitive),
	}
}
