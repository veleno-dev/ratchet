package rules

import (
	"bufio"
	_ "embed"
	"fmt"
	"strings"
	"sync"
)

//go:embed rules.yaml
var embeddedRulesYAML string

type Rule struct {
	ID          string
	Scope       string
	DefaultMode string
	Contract    bool
	Summary     string
}

type Catalog struct {
	Rules           []Rule
	JunkStems       []string
	SuppressMarkers map[string][]string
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

type catalogParser struct {
	cat     Catalog
	section string
	subLang string
	lineNo  int
}

func Parse(src string) (Catalog, error) {
	parser := catalogParser{
		cat: Catalog{
			SuppressMarkers: map[string][]string{},
			byID:            map[string]Rule{},
			junkSet:         map[string]bool{},
		},
	}
	sc := bufio.NewScanner(strings.NewReader(src))
	for sc.Scan() {
		parser.lineNo++
		raw := strings.TrimRight(sc.Text(), " \t\r")
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(raw) - len(strings.TrimLeft(raw, " "))
		if indent == 0 {
			parser.section = strings.TrimSuffix(trimmed, ":")
			parser.subLang = ""
			continue
		}
		if err := parser.parseLine(indent, trimmed); err != nil {
			return Catalog{}, err
		}
	}
	if err := sc.Err(); err != nil {
		return Catalog{}, err
	}
	return finalizeCatalog(parser.cat)
}

func (p *catalogParser) parseLine(indent int, trimmed string) error {
	switch p.section {
	case "rules":
		return p.parseRuleEntry(trimmed)
	case "junk_stems":
		stem := unquoteValue(strings.TrimPrefix(trimmed, "- "))
		if stem != "" {
			p.cat.JunkStems = append(p.cat.JunkStems, stem)
			p.cat.junkSet[strings.ToLower(stem)] = true
		}
		return nil
	case "suppress_markers":
		if indent == 2 && strings.HasSuffix(trimmed, ":") {
			p.subLang = strings.TrimSuffix(trimmed, ":")
			return nil
		}
		if p.subLang != "" && strings.HasPrefix(trimmed, "- ") {
			marker := unquoteValue(strings.TrimPrefix(trimmed, "- "))
			p.cat.SuppressMarkers[p.subLang] = append(p.cat.SuppressMarkers[p.subLang], marker)
		}
		return nil
	default:
		return fmt.Errorf("rules.yaml line %d: unknown section %q", p.lineNo, p.section)
	}
}

func (p *catalogParser) parseRuleEntry(trimmed string) error {
	if strings.HasPrefix(trimmed, "- ") {
		p.cat.Rules = append(p.cat.Rules, Rule{})
		trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))
	}
	if len(p.cat.Rules) == 0 {
		return fmt.Errorf("rules.yaml line %d: field before rule entry", p.lineNo)
	}
	k, v, ok := strings.Cut(trimmed, ":")
	if !ok {
		return fmt.Errorf("rules.yaml line %d: expected key: value", p.lineNo)
	}
	r := &p.cat.Rules[len(p.cat.Rules)-1]
	val := unquoteValue(v)
	switch strings.TrimSpace(k) {
	case "id":
		r.ID = NormalizeID(val)
	case "scope":
		r.Scope = strings.ToLower(val)
	case "default_mode":
		r.DefaultMode = strings.ToLower(val)
	case "contract":
		r.Contract = val == "true"
	case "summary":
		r.Summary = val
	default:
		return fmt.Errorf("rules.yaml line %d: unknown rule field %q", p.lineNo, strings.TrimSpace(k))
	}
	return nil
}

func finalizeCatalog(cat Catalog) (Catalog, error) {
	for _, r := range cat.Rules {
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
		cat.byID[r.ID] = r
	}
	return cat, nil
}

func unquoteValue(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) < 2 {
		return trimmed
	}
	first := trimmed[0]
	if (first == '"' || first == '\'') && trimmed[len(trimmed)-1] == first {
		return trimmed[1 : len(trimmed)-1]
	}
	return trimmed
}
