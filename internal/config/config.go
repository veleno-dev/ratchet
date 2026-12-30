package config

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/veleno-dev/ratchet/internal/rules"
)

type Caps struct {
	CmdLOC       int            `json:"cmd_loc"`
	CmdMethods   int            `json:"cmd_methods"`
	GodMethods   int            `json:"god_methods"`
	GodFiles     int            `json:"god_files"`
	FileLOC      int            `json:"file_loc"`
	FileLOCByExt map[string]int `json:"file_loc_by_ext,omitempty"`
	TestOnlyLOC  int            `json:"test_only_loc"`
	ParallelLOC  int            `json:"parallel_loc"`
}

func (c Caps) FileLOCFor(filePath string) int {
	if ext := strings.ToLower(path.Ext(filePath)); ext != "" && c.FileLOCByExt != nil {
		if capVal := c.FileLOCByExt[ext]; capVal > 0 {
			return capVal
		}
	}
	return c.FileLOC
}

type Slack struct {
	FileLOC    int `json:"file_loc"`
	CmdLOC     int `json:"cmd_loc"`
	GodMethods int `json:"god_methods"`
	FreezeLOC  int `json:"freeze_loc"`
}

type Window struct {
	Commits      int    `json:"commits"`
	Since        string `json:"since,omitempty"`
	MaxAdded     int    `json:"max_added"`
	MinDelPct    int    `json:"min_del_pct"`
	FileGrowth   int    `json:"file_growth"`
	CmdGrowth    int    `json:"cmd_growth"`
	FreezeGrowth int    `json:"freeze_growth"`
	ChurnCommits int    `json:"churn_commits"`
	MaxNewDirs   int    `json:"max_new_dirs"`
	GodMethods   int    `json:"god_methods"`
}

type FreezeRule struct {
	Path   string `json:"path"`
	Reason string `json:"reason,omitempty"`
}

type ImportRule struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Reason string `json:"reason,omitempty"`
}

type ProtectRule struct {
	Path       string   `json:"path"`
	AllowFiles []string `json:"allow_files,omitempty"`
	MaxFiles   int      `json:"max_files,omitempty"`
	MaxLOC     int      `json:"max_loc,omitempty"`
	Reason     string   `json:"reason,omitempty"`
}

type SyncGroupRule struct {
	Paths  []string `json:"paths"`
	Mode   string   `json:"mode,omitempty"`
	Reason string   `json:"reason,omitempty"`
}

type ChangedWithRule struct {
	When   string `json:"when"`
	Expect string `json:"expect"`
	Mode   string `json:"mode,omitempty"`
	Reason string `json:"reason,omitempty"`
}

type AppendOnlyRule struct {
	Path   string `json:"path"`
	Mode   string `json:"mode,omitempty"`
	Reason string `json:"reason,omitempty"`
}

type BlessOverride struct {
	Rule   string `json:"rule"`
	Target string `json:"target"`
	Commit string `json:"commit"`
	Reason string `json:"reason"`
}

type Waiver struct {
	Rule   string `json:"rule"`
	Target string `json:"target"`
	Reason string `json:"reason"`
}

type Quality struct {
	Mode                   string            `json:"mode"`
	RuleModes              map[string]string `json:"rule_modes,omitempty"`
	MaxTestChars           int               `json:"max_test_chars"`
	MaxTestWords           int               `json:"max_test_words"`
	MaxTestRunWords        int               `json:"max_test_run_words"`
	MaxCognitive           int               `json:"max_cognitive"`
	MaxParams              int               `json:"max_params"`
	NewFuncLOC             int               `json:"new_func_loc"`
	FuncLOCSlack           int               `json:"func_loc_slack"`
	TailMinFuncs           int               `json:"tail_min_funcs"`
	CloneMinTokens         int               `json:"clone_min_tokens"`
	NearDupPct             int               `json:"near_dup_pct"`
	NearDupMinLines        int               `json:"near_dup_min_lines"`
	HubMinFanIn            int               `json:"hub_min_fan_in"`
	HubMinFanOut           int               `json:"hub_min_fan_out"`
	IslandMinFiles         int               `json:"island_min_files"`
	MaxFileImportSyms      int               `json:"max_file_import_syms"`
	HistoryCommits         int               `json:"history_commits"`
	HotspotMinChurn        int               `json:"hotspot_min_churn"`
	HotspotMinCognitive    int               `json:"hotspot_min_cognitive"`
	TempSpikeRecent        int               `json:"temp_spike_recent"`
	TempSpikeMinRecent     int               `json:"temp_spike_min_recent"`
	CouplingMinCommits     int               `json:"coupling_min_commits"`
	CouplingMinPct         int               `json:"coupling_min_pct"`
	CouplingMaxCommitFiles int               `json:"coupling_max_commit_files"`
	RefDropMinBase         int               `json:"ref_drop_min_base"`
	RefExplosionMin        int               `json:"ref_explosion_min"`
	MaxComponentLOC        int               `json:"max_component_loc"`
	MaxComponentsPerFile   int               `json:"max_components_per_file"`
	MaxMixedLogicLOC       int               `json:"max_mixed_logic_loc"`
	MaxCallbackDepth       int               `json:"max_callback_depth"`
	MaxStateHooks          int               `json:"max_state_hooks"`
	MaxEffectHooks         int               `json:"max_effect_hooks"`
	MaxTSExports           int               `json:"max_ts_exports"`
	MaxPyTopLevel          int               `json:"max_py_top_level"`
}

func (q *Quality) SetRuleMode(rule, mode string) {
	if q.RuleModes == nil {
		q.RuleModes = map[string]string{}
	}
	q.RuleModes[rules.NormalizeID(rule)] = mode
}

type Config struct {
	Version       int               `json:"version"`
	Exclude       []string          `json:"exclude"`
	Caps          Caps              `json:"caps"`
	Slack         Slack             `json:"slack"`
	Window        Window            `json:"window"`
	Quality       Quality           `json:"quality"`
	Freeze        []FreezeRule      `json:"freeze"`
	ForbidImports []ImportRule      `json:"forbid_imports"`
	Protect       []ProtectRule     `json:"protect"`
	MustBeInSync  []SyncGroupRule   `json:"must_be_in_sync"`
	ChangedWith   []ChangedWithRule `json:"changed_with"`
	AppendOnly    []AppendOnlyRule  `json:"append_only"`
	Bless         []BlessOverride   `json:"bless"`
	Waivers       []Waiver          `json:"waivers"`
}

func Default() Config {
	return Config{
		Version: 1,
		Caps: Caps{
			CmdLOC:       1000,
			CmdMethods:   15,
			GodMethods:   30,
			GodFiles:     4,
			FileLOC:      800,
			FileLOCByExt: map[string]int{".tsx": 250, ".jsx": 250},
			TestOnlyLOC:  150,
			ParallelLOC:  150,
		},
		Slack: Slack{
			FileLOC:    50,
			CmdLOC:     60,
			GodMethods: 3,
			FreezeLOC:  15,
		},
		Window: Window{
			Commits:      15,
			MaxAdded:     8000,
			MinDelPct:    10,
			FileGrowth:   100,
			CmdGrowth:    120,
			FreezeGrowth: 30,
			ChurnCommits: 4,
			MaxNewDirs:   8,
			GodMethods:   6,
		},
		Quality: Quality{
			Mode:                   "",
			MaxTestChars:           50,
			MaxTestWords:           7,
			MaxTestRunWords:        5,
			MaxCognitive:           18,
			MaxParams:              5,
			NewFuncLOC:             90,
			FuncLOCSlack:           10,
			TailMinFuncs:           20,
			CloneMinTokens:         45,
			NearDupPct:             85,
			NearDupMinLines:        25,
			HubMinFanIn:            5,
			HubMinFanOut:           5,
			IslandMinFiles:         4,
			MaxFileImportSyms:      40,
			HistoryCommits:         50,
			HotspotMinChurn:        8,
			HotspotMinCognitive:    20,
			TempSpikeRecent:        10,
			TempSpikeMinRecent:     4,
			CouplingMinCommits:     5,
			CouplingMinPct:         60,
			CouplingMaxCommitFiles: 30,
			RefDropMinBase:         8,
			RefExplosionMin:        12,
			MaxComponentLOC:        100,
			MaxComponentsPerFile:   1,
			MaxMixedLogicLOC:       25,
			MaxCallbackDepth:       3,
			MaxStateHooks:          6,
			MaxEffectHooks:         3,
			MaxTSExports:           15,
			MaxPyTopLevel:          25,
		},
	}
}

func Load(repoRoot, explicitPath string) (Config, error) {
	cfgPath := explicitPath
	if cfgPath == "" {
		for _, name := range []string{"ratchet.yaml", "ratchet.yml", "ratchet.json"} {
			p := filepath.Join(repoRoot, name)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				cfgPath = p
				break
			}
		}
	}
	if cfgPath == "" {
		return Default(), nil
	}
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return Config{}, err
	}
	cfg := Default()
	if strings.HasSuffix(strings.ToLower(cfgPath), ".json") {
		if err := json.Unmarshal(data, &cfg); err != nil {
			return Config{}, fmt.Errorf("%s: %w", cfgPath, err)
		}
	} else {
		if err := parseYAML(data, &cfg); err != nil {
			return Config{}, fmt.Errorf("%s: %w", cfgPath, err)
		}
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, fmt.Errorf("%s: %w", cfgPath, err)
	}
	return cfg, nil
}

// ParseDuration parses a positive duration string supporting d (days), w (weeks),
// and standard Go time.ParseDuration units.
func ParseDuration(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("duration is empty")
	}
	var total time.Duration
	switch last := s[len(s)-1]; last {
	case 'd', 'w':
		numStr := s[:len(s)-1]
		unit := 24 * time.Hour
		if last == 'w' {
			unit = 7 * 24 * time.Hour
		}
		if numStr == "" || strings.ContainsAny(numStr, " \t\r\n") {
			return 0, fmt.Errorf("invalid duration %q", s)
		}
		n, err := strconv.ParseFloat(numStr, 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n <= 0 {
			return 0, fmt.Errorf("invalid duration %q", s)
		}
		if n > float64(math.MaxInt64)/float64(unit) {
			return 0, fmt.Errorf("duration overflow %q", s)
		}
		total = time.Duration(n * float64(unit))
	default:
		d, err := time.ParseDuration(s)
		if err != nil {
			return 0, fmt.Errorf("invalid duration %q: %w", s, err)
		}
		total = d
	}
	if total <= 0 {
		return 0, fmt.Errorf("duration must be positive, got %q", s)
	}
	if total < time.Second {
		return 0, fmt.Errorf("duration must be at least 1s, got %q", s)
	}
	return total, nil
}

func (c *Config) Validate() error {
	if c.Version != 0 && c.Version != 1 {
		return fmt.Errorf("unsupported version %d (expected 1)", c.Version)
	}
	if strings.TrimSpace(c.Window.Since) != "" {
		if _, err := ParseDuration(c.Window.Since); err != nil {
			return fmt.Errorf("window.since: %w", err)
		}
	}
	if err := c.Quality.Validate(); err != nil {
		return err
	}
	if err := c.validateBasicRules(); err != nil {
		return err
	}
	if err := c.validateProtect(); err != nil {
		return err
	}
	if err := c.validateContracts(); err != nil {
		return err
	}
	return c.validateWaivers()
}

func (c *Config) validateBasicRules() error {
	for i, f := range c.Freeze {
		if strings.TrimSpace(f.Path) == "" {
			return fmt.Errorf("freeze[%d]: path is required", i)
		}
	}
	for i, r := range c.ForbidImports {
		if strings.TrimSpace(r.From) == "" || strings.TrimSpace(r.To) == "" {
			return fmt.Errorf("forbid_imports[%d]: from and to are required", i)
		}
	}
	return nil
}

func (c *Config) validateWaivers() error {
	for i, w := range c.Waivers {
		if strings.TrimSpace(w.Rule) == "" || strings.TrimSpace(w.Target) == "" {
			return fmt.Errorf("waivers[%d]: rule and target are required", i)
		}
		if strings.TrimSpace(w.Reason) == "" {
			return fmt.Errorf("waivers[%d]: reason is required", i)
		}
	}
	return nil
}

func (c *Config) validateProtect() error {
	for i, p := range c.Protect {
		if err := validateProtectRule(i, p); err != nil {
			return err
		}
	}
	return nil
}

func validateProtectRule(i int, p ProtectRule) error {
	trimmedPath := strings.TrimSpace(p.Path)
	if trimmedPath == "" {
		return fmt.Errorf("protect[%d]: path is required", i)
	}
	if strings.Trim(trimmedPath, "/") == "" {
		return fmt.Errorf("protect[%d]: path must not be slash-only", i)
	}
	if p.MaxFiles < 0 || p.MaxLOC < 0 {
		return fmt.Errorf("protect[%d]: max_files and max_loc must be non-negative", i)
	}
	if len(p.AllowFiles) == 0 && p.MaxFiles == 0 && p.MaxLOC == 0 {
		return fmt.Errorf("protect[%d]: at least one of allow_files, max_files, or max_loc is required", i)
	}
	for j, pat := range p.AllowFiles {
		if strings.TrimSpace(pat) == "" {
			return fmt.Errorf("protect[%d]: allow_files[%d] must not be empty", i, j)
		}
	}
	return nil
}

func (c Config) IsWaived(rule, target string) bool {
	for _, w := range c.Waivers {
		if w.Rule == rule && (w.Target == target || MatchGlob(w.Target, target)) {
			return true
		}
	}
	return false
}

// MatchGlob supports '*', '?' and '**' across slash-separated paths.
func MatchGlob(pattern, value string) bool {
	pattern = strings.TrimPrefix(path.Clean(pattern), "./")
	value = strings.TrimPrefix(path.Clean(value), "./")
	if pattern == "" {
		return false
	}
	if pattern == value {
		return true
	}
	return matchSegs(strings.Split(pattern, "/"), strings.Split(value, "/"))
}

func matchSegs(p, v []string) bool {
	for len(p) > 0 {
		if p[0] == "**" {
			if len(p) == 1 {
				return true
			}
			for i := 0; i <= len(v); i++ {
				if matchSegs(p[1:], v[i:]) {
					return true
				}
			}
			return false
		}
		if len(v) == 0 {
			return false
		}
		ok, err := path.Match(p[0], v[0])
		if err != nil || !ok {
			return false
		}
		p, v = p[1:], v[1:]
	}
	return len(v) == 0
}
