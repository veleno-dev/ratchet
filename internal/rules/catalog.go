package rules

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	"go.yaml.in/yaml/v3"
)

//go:embed rules.yaml
var embeddedRulesYAML string

type Rule struct {
	ID          string `yaml:"id"`
	Scope       string `yaml:"scope"`
	DefaultMode string `yaml:"default_mode"`
	Contract    bool   `yaml:"contract"`
	Summary     string `yaml:"summary"`
}

type Catalog struct {
	Rules           []Rule              `yaml:"rules"`
	JunkStems       []string            `yaml:"junk_stems"`
	SuppressMarkers map[string][]string `yaml:"suppress_markers"`
	byID            map[string]Rule
	junkSet         map[string]bool
}

var (
	catalogOnce sync.Once
	cachedCat   Catalog
	cachedErr   error
)

func Load() Catalog {
	catalogOnce.Do(func() {
		cachedCat, cachedErr = Parse(embeddedRulesYAML)
	})
	if cachedErr != nil {
		panic("rules: invalid embedded rules.yaml: " + cachedErr.Error())
	}
	return cachedCat
}

func (c Catalog) Lookup(id string) (Rule, bool) {
	r, ok := c.byID[NormalizeID(id)]
	return r, ok
}

func (c Catalog) DefaultMode(id string) string {
	if r, ok := c.Lookup(id); ok && r.DefaultMode != "" {
		return r.DefaultMode
	}
	return "warn"
}

func (c Catalog) AllIDs() []string {
	out := make([]string, len(c.Rules))
	for i, r := range c.Rules {
		out[i] = r.ID
	}
	return out
}

func (c Catalog) UniversalContractRules() []Rule {
	var out []Rule
	for _, r := range c.Rules {
		if r.Scope == "universal" && r.Contract {
			out = append(out, r)
		}
	}
	return out
}

func (c Catalog) IsJunkStem(stem string) bool {
	return c.junkSet[strings.ToLower(strings.TrimSpace(stem))]
}

func (c Catalog) Suppressors(lang string) []string {
	return c.SuppressMarkers[strings.ToLower(strings.TrimSpace(lang))]
}

func NormalizeID(raw string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(raw)), "_", "-")
}

func Parse(src string) (Catalog, error) {
	cat := Catalog{
		SuppressMarkers: map[string][]string{},
		byID:            map[string]Rule{},
		junkSet:         map[string]bool{},
	}
	dec := yaml.NewDecoder(bytes.NewReader([]byte(src)))
	dec.KnownFields(true)
	if err := dec.Decode(&cat); err != nil && !errors.Is(err, io.EOF) {
		return Catalog{}, fmt.Errorf("rules.yaml: %w", err)
	}
	return finalizeCatalog(cat)
}

func finalizeCatalog(cat Catalog) (Catalog, error) {
	if cat.SuppressMarkers == nil {
		cat.SuppressMarkers = map[string][]string{}
	}
	cat.byID = make(map[string]Rule, len(cat.Rules))
	cat.junkSet = make(map[string]bool, len(cat.JunkStems))
	for _, stem := range cat.JunkStems {
		if trimmed := strings.ToLower(strings.TrimSpace(stem)); trimmed != "" {
			cat.junkSet[trimmed] = true
		}
	}
	for i := range cat.Rules {
		r := &cat.Rules[i]
		r.ID = NormalizeID(r.ID)
		r.Scope = strings.ToLower(strings.TrimSpace(r.Scope))
		r.DefaultMode = strings.ToLower(strings.TrimSpace(r.DefaultMode))
		if r.ID == "" {
			return Catalog{}, fmt.Errorf("rules.yaml: rule missing id")
		}
		if _, dup := cat.byID[r.ID]; dup {
			return Catalog{}, fmt.Errorf("rules.yaml: duplicate rule %q", r.ID)
		}
		switch r.DefaultMode {
		case "error", "warn", "off":
		default:
			return Catalog{}, fmt.Errorf("rules.yaml: rule %q invalid default_mode %q", r.ID, r.DefaultMode)
		}
		cat.byID[r.ID] = *r
	}
	return cat, nil
}
