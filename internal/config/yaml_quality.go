package config

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/veleno-dev/ratchet/internal/rules"
)

func (q Quality) RuleMode(rule string) string {
	id := rules.NormalizeID(rule)
	if q.RuleModes != nil {
		if override := q.RuleModes[id]; override != "" {
			return override
		}
		for rawKey, override := range q.RuleModes {
			if override != "" && rules.NormalizeID(rawKey) == id {
				return override
			}
		}
	}
	if q.Mode != "" {
		return q.Mode
	}
	return rules.Load().DefaultMode(id)
}

func validQualityMode(mode string) bool {
	return mode == "" || mode == "off" || mode == "warn" || mode == "error"
}

func qualityIntPointers(q *Quality) map[string]*int {
	return map[string]*int{
		"max_test_chars":            &q.MaxTestChars,
		"max_test_words":            &q.MaxTestWords,
		"max_test_run_words":        &q.MaxTestRunWords,
		"max_cognitive":             &q.MaxCognitive,
		"max_params":                &q.MaxParams,
		"new_func_loc":              &q.NewFuncLOC,
		"func_loc_slack":            &q.FuncLOCSlack,
		"tail_min_funcs":            &q.TailMinFuncs,
		"clone_min_tokens":          &q.CloneMinTokens,
		"near_dup_pct":              &q.NearDupPct,
		"near_dup_min_lines":        &q.NearDupMinLines,
		"hub_min_fan_in":            &q.HubMinFanIn,
		"hub_min_fan_out":           &q.HubMinFanOut,
		"island_min_files":          &q.IslandMinFiles,
		"max_file_import_syms":      &q.MaxFileImportSyms,
		"history_commits":           &q.HistoryCommits,
		"hotspot_min_churn":         &q.HotspotMinChurn,
		"hotspot_min_cognitive":     &q.HotspotMinCognitive,
		"temp_spike_recent":         &q.TempSpikeRecent,
		"temp_spike_min_recent":     &q.TempSpikeMinRecent,
		"coupling_min_commits":      &q.CouplingMinCommits,
		"coupling_min_pct":          &q.CouplingMinPct,
		"coupling_max_commit_files": &q.CouplingMaxCommitFiles,
		"ref_drop_min_base":         &q.RefDropMinBase,
		"ref_explosion_min":         &q.RefExplosionMin,
		"max_component_loc":         &q.MaxComponentLOC,
		"max_components_per_file":   &q.MaxComponentsPerFile,
		"max_mixed_logic_loc":       &q.MaxMixedLogicLOC,
		"max_callback_depth":        &q.MaxCallbackDepth,
		"max_state_hooks":           &q.MaxStateHooks,
		"max_effect_hooks":          &q.MaxEffectHooks,
		"max_ts_exports":            &q.MaxTSExports,
		"max_py_top_level":          &q.MaxPyTopLevel,
	}
}

func (q Quality) Validate() error {
	if !validQualityMode(q.Mode) {
		return fmt.Errorf("quality.mode: invalid mode %q (expected off, warn, or error)", q.Mode)
	}
	cat := rules.Load()
	keys := make([]string, 0, len(q.RuleModes))
	for k := range q.RuleModes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		id := rules.NormalizeID(k)
		if _, ok := cat.Lookup(id); !ok {
			return fmt.Errorf("quality.%s: unknown rule %q", strings.ReplaceAll(id, "-", "_"), k)
		}
		mode := q.RuleModes[k]
		if !validQualityMode(mode) {
			return fmt.Errorf("quality.%s: invalid mode %q (expected off, warn, or error)", strings.ReplaceAll(id, "-", "_"), mode)
		}
		if k != id {
			delete(q.RuleModes, k)
			q.RuleModes[id] = mode
		}
	}
	copyQ := q
	ptrs := qualityIntPointers(&copyQ)
	intKeys := make([]string, 0, len(ptrs))
	for k := range ptrs {
		intKeys = append(intKeys, k)
	}
	sort.Strings(intKeys)
	for _, name := range intKeys {
		if val := *ptrs[name]; val < 0 {
			return fmt.Errorf("quality.%s: must be non-negative, got %d", name, val)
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
	if key == "mode" {
		quality.Mode = value
		return nil
	}
	if _, known := rules.Load().Lookup(key); known {
		quality.SetRuleMode(key, value)
		return nil
	}
	if ptr, ok := qualityIntPointers(quality)[key]; ok {
		num, err := strconv.Atoi(value)
		if err != nil || num < 0 {
			return fmt.Errorf("line %d: invalid integer %q for quality.%s", lineNo, val, key)
		}
		*ptr = num
		return nil
	}
	return fmt.Errorf("line %d: unknown quality field %q", lineNo, key)
}
