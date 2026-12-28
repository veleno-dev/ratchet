package config

import (
	"fmt"
	"strconv"
)

func (q Quality) RuleMode(rule string) string {
	var override string
	switch rule {
	case "forbidden-suffix":
		override = q.ForbiddenSuffix
	case "test-name":
		override = q.TestName
	case "telescoping-wrapper":
		override = q.TelescopingWrapper
	case "file-hygiene":
		override = q.FileHygiene
	case "code-golf":
		override = q.CodeGolf
	case "func-complexity":
		override = q.FuncComplexity
	case "func-params":
		override = q.FuncParams
	case "func-tail":
		override = q.FuncTail
	case "ast-clone":
		override = q.ASTClone
	case "near-duplicate":
		override = q.NearDuplicate
	case "pkg-hub":
		override = q.PkgHub
	case "pkg-island":
		override = q.PkgIsland
	case "file-import-weight":
		override = q.FileImportWeight
	case "churn-hotspot":
		override = q.ChurnHotspot
	case "temp-spike":
		override = q.TempSpike
	case "temporal-coupling":
		override = q.TemporalCoupling
	case "ref-drop":
		override = q.RefDrop
	case "ref-explosion":
		override = q.RefExplosion
	}
	if override != "" {
		return override
	}
	if q.Mode != "" {
		return q.Mode
	}
	switch rule {
	case "forbidden-suffix", "telescoping-wrapper", "file-hygiene", "code-golf":
		return "error"
	default:
		return "warn"
	}
}

func validQualityMode(mode string) bool {
	return mode == "" || mode == "off" || mode == "warn" || mode == "error"
}

func (q Quality) Validate() error {
	modes := []struct {
		name  string
		value string
	}{
		{"quality.mode", q.Mode},
		{"quality.forbidden_suffix", q.ForbiddenSuffix},
		{"quality.test_name", q.TestName},
		{"quality.telescoping_wrapper", q.TelescopingWrapper},
		{"quality.file_hygiene", q.FileHygiene},
		{"quality.code_golf", q.CodeGolf},
		{"quality.func_complexity", q.FuncComplexity},
		{"quality.func_params", q.FuncParams},
		{"quality.func_tail", q.FuncTail},
		{"quality.ast_clone", q.ASTClone},
		{"quality.near_duplicate", q.NearDuplicate},
		{"quality.pkg_hub", q.PkgHub},
		{"quality.pkg_island", q.PkgIsland},
		{"quality.file_import_weight", q.FileImportWeight},
		{"quality.churn_hotspot", q.ChurnHotspot},
		{"quality.temp_spike", q.TempSpike},
		{"quality.temporal_coupling", q.TemporalCoupling},
		{"quality.ref_drop", q.RefDrop},
		{"quality.ref_explosion", q.RefExplosion},
	}
	for _, field := range modes {
		if !validQualityMode(field.value) {
			return fmt.Errorf("%s: invalid mode %q (expected off, warn, or error)", field.name, field.value)
		}
	}
	thresholds := []struct {
		name  string
		value int
	}{
		{"quality.max_test_chars", q.MaxTestChars},
		{"quality.max_test_words", q.MaxTestWords},
		{"quality.max_test_run_words", q.MaxTestRunWords},
		{"quality.max_cognitive", q.MaxCognitive},
		{"quality.max_params", q.MaxParams},
		{"quality.new_func_loc", q.NewFuncLOC},
		{"quality.tail_min_funcs", q.TailMinFuncs},
		{"quality.clone_min_tokens", q.CloneMinTokens},
		{"quality.near_dup_pct", q.NearDupPct},
		{"quality.near_dup_min_lines", q.NearDupMinLines},
		{"quality.hub_min_fan_in", q.HubMinFanIn},
		{"quality.hub_min_fan_out", q.HubMinFanOut},
		{"quality.island_min_files", q.IslandMinFiles},
		{"quality.max_file_import_syms", q.MaxFileImportSyms},
		{"quality.history_commits", q.HistoryCommits},
		{"quality.hotspot_min_churn", q.HotspotMinChurn},
		{"quality.hotspot_min_cognitive", q.HotspotMinCognitive},
		{"quality.temp_spike_recent", q.TempSpikeRecent},
		{"quality.temp_spike_min_recent", q.TempSpikeMinRecent},
		{"quality.coupling_min_commits", q.CouplingMinCommits},
		{"quality.coupling_min_pct", q.CouplingMinPct},
		{"quality.coupling_max_commit_files", q.CouplingMaxCommitFiles},
		{"quality.ref_drop_min_base", q.RefDropMinBase},
		{"quality.ref_explosion_min", q.RefExplosionMin},
	}
	for _, field := range thresholds {
		if field.value < 0 {
			return fmt.Errorf("%s: must be non-negative, got %d", field.name, field.value)
		}
	}
	if q.NearDupPct > 100 {
		return fmt.Errorf("quality.near_dup_pct: must be <= 100, got %d", q.NearDupPct)
	}
	if q.CouplingMinPct > 100 {
		return fmt.Errorf("quality.coupling_min_pct: must be <= 100, got %d", q.CouplingMinPct)
	}
	return nil
}

func parseQualityLine(quality *Quality, trimmed string, lineNo int) error {
	key, val, ok := splitKV(trimmed)
	if !ok {
		return fmt.Errorf("line %d: expected key: value under quality", lineNo)
	}
	value := unquote(val)
	switch key {
	case "mode":
		quality.Mode = value
	case "forbidden_suffix":
		quality.ForbiddenSuffix = value
	case "test_name":
		quality.TestName = value
	case "telescoping_wrapper":
		quality.TelescopingWrapper = value
	case "file_hygiene":
		quality.FileHygiene = value
	case "code_golf":
		quality.CodeGolf = value
	case "func_complexity":
		quality.FuncComplexity = value
	case "func_params":
		quality.FuncParams = value
	case "func_tail":
		quality.FuncTail = value
	case "ast_clone":
		quality.ASTClone = value
	case "near_duplicate":
		quality.NearDuplicate = value
	case "pkg_hub":
		quality.PkgHub = value
	case "pkg_island":
		quality.PkgIsland = value
	case "file_import_weight":
		quality.FileImportWeight = value
	case "churn_hotspot":
		quality.ChurnHotspot = value
	case "temp_spike":
		quality.TempSpike = value
	case "temporal_coupling":
		quality.TemporalCoupling = value
	case "ref_drop":
		quality.RefDrop = value
	case "ref_explosion":
		quality.RefExplosion = value
	case "max_test_chars", "max_test_words", "max_test_run_words", "max_cognitive", "max_params", "new_func_loc", "tail_min_funcs",
		"clone_min_tokens", "near_dup_pct", "near_dup_min_lines", "hub_min_fan_in", "hub_min_fan_out", "island_min_files", "max_file_import_syms",
		"history_commits", "hotspot_min_churn", "hotspot_min_cognitive", "temp_spike_recent", "temp_spike_min_recent",
		"coupling_min_commits", "coupling_min_pct", "coupling_max_commit_files", "ref_drop_min_base", "ref_explosion_min":
		num, err := strconv.Atoi(value)
		if err != nil || num < 0 {
			return fmt.Errorf("line %d: invalid integer %q for quality.%s", lineNo, val, key)
		}
		setQualityThreshold(quality, key, num)
	default:
		return fmt.Errorf("line %d: unknown quality field %q", lineNo, key)
	}
	return nil
}

func setQualityThreshold(quality *Quality, key string, value int) {
	switch key {
	case "max_test_chars":
		quality.MaxTestChars = value
	case "max_test_words":
		quality.MaxTestWords = value
	case "max_test_run_words":
		quality.MaxTestRunWords = value
	case "max_cognitive":
		quality.MaxCognitive = value
	case "max_params":
		quality.MaxParams = value
	case "new_func_loc":
		quality.NewFuncLOC = value
	case "tail_min_funcs":
		quality.TailMinFuncs = value
	case "clone_min_tokens":
		quality.CloneMinTokens = value
	case "near_dup_pct":
		quality.NearDupPct = value
	case "near_dup_min_lines":
		quality.NearDupMinLines = value
	case "hub_min_fan_in":
		quality.HubMinFanIn = value
	case "hub_min_fan_out":
		quality.HubMinFanOut = value
	case "island_min_files":
		quality.IslandMinFiles = value
	case "max_file_import_syms":
		quality.MaxFileImportSyms = value
	case "history_commits":
		quality.HistoryCommits = value
	case "hotspot_min_churn":
		quality.HotspotMinChurn = value
	case "hotspot_min_cognitive":
		quality.HotspotMinCognitive = value
	case "temp_spike_recent":
		quality.TempSpikeRecent = value
	case "temp_spike_min_recent":
		quality.TempSpikeMinRecent = value
	case "coupling_min_commits":
		quality.CouplingMinCommits = value
	case "coupling_min_pct":
		quality.CouplingMinPct = value
	case "coupling_max_commit_files":
		quality.CouplingMaxCommitFiles = value
	case "ref_drop_min_base":
		quality.RefDropMinBase = value
	case "ref_explosion_min":
		quality.RefExplosionMin = value
	}
}
