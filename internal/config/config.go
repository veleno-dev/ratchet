package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

type Caps struct {
	CmdLOC      int `json:"cmd_loc"`
	CmdMethods  int `json:"cmd_methods"`
	GodMethods  int `json:"god_methods"`
	GodFiles    int `json:"god_files"`
	FileLOC     int `json:"file_loc"`
	TestOnlyLOC int `json:"test_only_loc"`
	ParallelLOC int `json:"parallel_loc"`
}

type Slack struct {
	FileLOC    int `json:"file_loc"`
	CmdLOC     int `json:"cmd_loc"`
	GodMethods int `json:"god_methods"`
	FreezeLOC  int `json:"freeze_loc"`
}

type Window struct {
	Commits      int `json:"commits"`
	MaxAdded     int `json:"max_added"`
	MinDelPct    int `json:"min_del_pct"`
	FileGrowth   int `json:"file_growth"`
	CmdGrowth    int `json:"cmd_growth"`
	FreezeGrowth int `json:"freeze_growth"`
	ChurnCommits int `json:"churn_commits"`
	MaxNewDirs   int `json:"max_new_dirs"`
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

type Waiver struct {
	Rule   string `json:"rule"`
	Target string `json:"target"`
	Reason string `json:"reason"`
}

type Config struct {
	Version       int          `json:"version"`
	Exclude       []string     `json:"exclude"`
	Caps          Caps         `json:"caps"`
	Slack         Slack        `json:"slack"`
	Window        Window       `json:"window"`
	Freeze        []FreezeRule `json:"freeze"`
	ForbidImports []ImportRule `json:"forbid_imports"`
	Waivers       []Waiver     `json:"waivers"`
}

func Default() Config {
	return Config{
		Version: 1,
		Caps: Caps{
			CmdLOC:      1000,
			CmdMethods:  15,
			GodMethods:  30,
			GodFiles:    4,
			FileLOC:     800,
			TestOnlyLOC: 150,
			ParallelLOC: 150,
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

func (c *Config) Validate() error {
	if c.Version != 0 && c.Version != 1 {
		return fmt.Errorf("unsupported version %d (expected 1)", c.Version)
	}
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
