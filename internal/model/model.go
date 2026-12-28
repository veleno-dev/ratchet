package model

import "strings"

type Lang string

const (
	LangGo  Lang = "go"
	LangTS  Lang = "ts"
	LangPy  Lang = "py"
	LangGD  Lang = "gd"
	LangCPP Lang = "cpp"
)

const (
	SeverityError = "error"
	SeverityWarn  = "warn"
)

type SourceFile struct {
	Path string
	Data []byte
}

type TypeFact struct {
	Pkg        string
	Dir        string
	Name       string
	Lang       Lang
	IsMain     bool
	DefFile    string
	Files      []string
	LOC        int
	Methods    []string
	FieldTypes []string
	BodyRefs   []string
	ProdRefs   int
	TestRefs   int
}

type FileFact struct {
	Path        string
	Dir         string
	Pkg         string
	Lang        Lang
	IsTest      bool
	IsMain      bool
	LOC         int
	Imports     []string
	RawImports  []string
	IdentRefs   map[string]int
	Types       []TypeFact
	Factories   map[string]string
	HasTestOnly bool
}

type FileSize struct {
	Path string `json:"path"`
	Lang Lang   `json:"lang"`
	LOC  int    `json:"loc"`
}

type TypeSummary struct {
	Key      string `json:"key"`
	Pkg      string `json:"pkg"`
	Dir      string `json:"dir"`
	File     string `json:"file,omitempty"`
	Name     string `json:"name"`
	Lang     Lang   `json:"lang"`
	IsMain   bool   `json:"is_main"`
	Methods  int    `json:"methods"`
	Files    int    `json:"files"`
	LOC      int    `json:"loc"`
	ProdRefs int    `json:"prod_refs"`
	TestRefs int    `json:"test_refs"`
}

type ParallelPair struct {
	Key      string `json:"key"`
	Dir      string `json:"dir"`
	Lang     Lang   `json:"lang"`
	A        string `json:"a"`
	B        string `json:"b"`
	Shared   int    `json:"shared"`
	ALOC     int    `json:"a_loc"`
	BLOC     int    `json:"b_loc"`
	AProdRef int    `json:"a_prod_refs"`
	BProdRef int    `json:"b_prod_refs"`
}

type ImportViolation struct {
	Key    string `json:"key"`
	From   string `json:"from"`
	Import string `json:"import"`
	Rule   string `json:"rule"`
	Reason string `json:"reason,omitempty"`
}

type QualityFinding struct {
	Rule    string `json:"rule"`
	Key     string `json:"key"`
	Target  string `json:"target"`
	File    string `json:"file,omitempty"`
	Line    int    `json:"line,omitempty"`
	Message string `json:"message"`
	Fix     string `json:"fix,omitempty"`
}

type FuncMetric struct {
	Key       string `json:"key"`
	File      string `json:"file"`
	Line      int    `json:"line"`
	Name      string `json:"name"`
	LOC       int    `json:"loc"`
	Params    int    `json:"params"`
	Cognitive int    `json:"cognitive"`
	IsTest    bool   `json:"is_test"`
}

type FuncTailStats struct {
	Count int `json:"count"`
	P50   int `json:"p50"`
	P95   int `json:"p95"`
	P99   int `json:"p99"`
	Max   int `json:"max"`
}

type PkgHubMetric struct {
	Pkg    string `json:"pkg"`
	Dir    string `json:"dir"`
	FanIn  int    `json:"fan_in"`
	FanOut int    `json:"fan_out"`
}

type PkgIslandMetric struct {
	Pkg     string `json:"pkg"`
	Dir     string `json:"dir"`
	Files   int    `json:"files"`
	Islands int    `json:"islands"`
}

type TypeRefStat struct {
	Key      string
	Name     string
	File     string
	ProdRefs int
	LOC      int
}

type Report struct {
	FileCount         int                        `json:"file_count"`
	ProdLOC           int                        `json:"prod_loc"`
	TestLOC           int                        `json:"test_loc"`
	ProdLOCByLang     map[Lang]int               `json:"prod_loc_by_lang"`
	CmdBins           map[string]int             `json:"cmd_bins"`
	DirLOC            map[string]int             `json:"dir_loc"`
	FileLOC           map[string]int             `json:"-"`
	FileImportWeights map[string]int             `json:"-"`
	TypeRefs          map[string]TypeRefStat     `json:"-"`
	FileRefs          map[string]int             `json:"-"`
	DirImportEdges    map[string]map[string]bool `json:"-"`
	FileCodeEdges     map[string]map[string]bool `json:"-"`
	BigFiles          []FileSize                 `json:"big_files"`
	AllDirs           []string                   `json:"all_dirs"`
	InternalPkgs      []string                   `json:"internal_pkgs"`
	UnwiredPkgs       []string                   `json:"unwired_pkgs"`
	GodTypes          []TypeSummary              `json:"god_types"`
	TestOnlyTypes     []TypeSummary              `json:"test_only_types"`
	Parallels         []ParallelPair             `json:"parallels"`
	ForbiddenImports  []ImportViolation          `json:"forbidden_imports"`
	QualityFindings   []QualityFinding           `json:"quality_findings,omitempty"`
	FuncMetrics       []FuncMetric               `json:"-"`
	FuncTail          FuncTailStats              `json:"func_tail,omitempty"`
	PkgHubs           []PkgHubMetric             `json:"pkg_hubs,omitempty"`
	PkgIslands        []PkgIslandMetric          `json:"pkg_islands,omitempty"`
	NearDuplicates    []QualityFinding           `json:"near_duplicates,omitempty"`
}

type Violation struct {
	Rule     string `json:"rule"`
	Severity string `json:"severity,omitempty"`
	Target   string `json:"target"`
	File     string `json:"file,omitempty"`
	Line     int    `json:"line,omitempty"`
	Message  string `json:"message"`
	Fix      string `json:"fix,omitempty"`
	Base     int    `json:"base,omitempty"`
	Head     int    `json:"head,omitempty"`
}

func (v Violation) IsWarning() bool {
	return v.Severity == SeverityWarn
}

func CountBySeverity(viols []Violation) (errors, warnings int) {
	for _, v := range viols {
		if v.IsWarning() {
			warnings++
		} else {
			errors++
		}
	}
	return errors, warnings
}

func ShouldFail(viols []Violation, failOnWarn bool) bool {
	errors, warnings := CountBySeverity(viols)
	if errors > 0 {
		return true
	}
	return failOnWarn && warnings > 0
}

func (r Report) OverCapCmdBins(maxCmdLOC int) []string {
	var out []string
	for bin, loc := range r.CmdBins {
		if loc > maxCmdLOC {
			out = append(out, bin)
		}
	}
	return out
}

func (r Report) MaxCmdBin() (string, int) {
	bestBin, bestLOC := "", 0
	for bin, loc := range r.CmdBins {
		if loc > bestLOC || (loc == bestLOC && bin < bestBin) {
			bestBin, bestLOC = bin, loc
		}
	}
	return bestBin, bestLOC
}

func (r Report) PrefixLOC(prefix string) int {
	prefix = strings.TrimSuffix(strings.TrimPrefix(prefix, "./"), "/")
	total := 0
	for dir, loc := range r.DirLOC {
		if dir == prefix || strings.HasPrefix(dir, prefix+"/") {
			total += loc
		}
	}
	return total
}
