package lang

import (
	"fmt"
	"path"

	"github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars"
	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
	"github.com/veleno-dev/ratchet/internal/source"
)

type TreeFunc struct {
	Name        string
	Scope       string
	QualName    string
	ClassName   string
	ParentName  string
	Node        *gotreesitter.Node
	Body        *gotreesitter.Node
	Line        int
	EndLine     int
	Params      int
	IsTopLevel  bool
	IsDecorator bool
	HasVarArgs  bool
	HasKwArgs   bool
	NestedCount int
}

type TreeSpec struct {
	Lang               model.Lang
	Grammar            func(filePath string) string
	IdentTypes         map[string]bool
	StringTypes        map[string]bool
	NumberTypes        map[string]bool
	CommentTypes       map[string]bool
	KeywordTokens      map[string]bool
	BranchTypes        map[string]bool
	FlatBranchTypes    map[string]bool
	ElseClauseType     string
	IfStmtType         string
	BoolOpType         string
	BoolOpTokens       map[string]bool
	TernaryType        string
	TernaryKeySuffix   string
	StmtContainerTypes map[string]bool
	SemicolonKeySuffix string
	ExtractFile        func(ctx *TreeContext, fact *model.FileFact) []TreeFunc
	InspectQuality     func(ctx *TreeContext, funcs []TreeFunc, cfg config.Config) []model.QualityFinding
}

type TreeContext struct {
	File model.SourceFile
	Dir  string
	Tree *gotreesitter.BoundTree
	Spec TreeSpec
}

func (c *TreeContext) Type(n *gotreesitter.Node) string {
	if n == nil {
		return ""
	}
	return c.Tree.NodeType(n)
}

func (c *TreeContext) Text(n *gotreesitter.Node) string {
	if n == nil {
		return ""
	}
	return c.Tree.NodeText(n)
}

func (c *TreeContext) Field(n *gotreesitter.Node, name string) *gotreesitter.Node {
	if n == nil {
		return nil
	}
	return c.Tree.ChildByField(n, name)
}

func (c *TreeContext) StartLine(n *gotreesitter.Node) int {
	if n == nil {
		return 0
	}
	return int(n.StartPoint().Row) + 1
}

func (c *TreeContext) EndLine(n *gotreesitter.Node) int {
	if n == nil {
		return 0
	}
	return int(n.EndPoint().Row) + 1
}

func (c *TreeContext) Finding(rule, keySuffix string, line int, message, fix string) model.QualityFinding {
	key := c.File.Path + ":" + keySuffix
	return model.QualityFinding{
		Rule:    rule,
		Key:     key,
		Target:  key,
		File:    c.File.Path,
		Line:    line,
		Message: message,
		Fix:     fix,
	}
}

type treeAnalyzer struct {
	spec TreeSpec
}

func newTreeAnalyzer(spec TreeSpec) Analyzer {
	return treeAnalyzer{spec: spec}
}

func (a treeAnalyzer) Lang() model.Lang { return a.spec.Lang }

func (a treeAnalyzer) Analyze(files []model.SourceFile, cfg config.Config) Result {
	res := Result{Lang: a.spec.Lang}
	for _, sf := range files {
		detected, ok := source.DetectLang(sf.Path)
		if !ok || detected != a.spec.Lang || source.IsGenerated(sf.Path, sf.Data) {
			continue
		}
		analyzeTreeFileCached(a, sf, cfg, &res)
	}
	return res
}

func parseSource(grammarName string, data []byte) (*gotreesitter.BoundTree, error) {
	entry := grammars.DetectLanguageByName(grammarName)
	if entry == nil {
		return nil, fmt.Errorf("unknown gotreesitter grammar %q", grammarName)
	}
	tree, err := entry.Parse(data)
	if err != nil {
		return nil, err
	}
	return gotreesitter.Bind(tree), nil
}

func (a treeAnalyzer) analyzeFile(sf model.SourceFile, cfg config.Config, res *Result) {
	dir := fileDir(sf.Path)
	fact := model.FileFact{
		Path:      sf.Path,
		Dir:       dir,
		Pkg:       dir,
		Lang:      a.spec.Lang,
		IsTest:    source.IsTestFile(sf.Path),
		LOC:       source.CountLines(sf.Data),
		IdentRefs: map[string]int{},
	}
	bt, err := parseSource(a.spec.Grammar(sf.Path), sf.Data)
	if err != nil {
		res.Files = append(res.Files, fact)
		return
	}
	defer bt.Release()

	ctx := &TreeContext{File: sf, Dir: dir, Tree: bt, Spec: a.spec}
	collectIdentRefs(ctx, bt.RootNode(), fact.IdentRefs)
	var funcs []TreeFunc
	if a.spec.ExtractFile != nil {
		funcs = a.spec.ExtractFile(ctx, &fact)
	}
	res.Files = append(res.Files, fact)
	if fact.IsTest {
		return
	}

	for _, fn := range funcs {
		res.Funcs = append(res.Funcs, buildFuncMetric(ctx, fn))
		if finding, ok := vowellessFinding(sf.Path, fn.Scope, fn.Name, fn.Line); ok {
			res.QualityFindings = append(res.QualityFindings, finding)
		}
	}
	res.cloneBlocks = append(res.cloneBlocks, emitTreeClones(ctx, funcs)...)
	res.QualityFindings = append(res.QualityFindings, scanTreeUniversalQuality(ctx)...)
	if a.spec.InspectQuality != nil {
		res.QualityFindings = append(res.QualityFindings, a.spec.InspectQuality(ctx, funcs, cfg)...)
	}
}

func fileDir(p string) string {
	dir := path.Dir(p)
	if dir == "." {
		return ""
	}
	return dir
}

func collectIdentRefs(ctx *TreeContext, root *gotreesitter.Node, refs map[string]int) {
	if root == nil || len(ctx.Spec.IdentTypes) == 0 {
		return
	}
	gotreesitter.Walk(root, func(n *gotreesitter.Node, _ int) gotreesitter.WalkAction {
		typ := ctx.Type(n)
		if ctx.Spec.CommentTypes[typ] || ctx.Spec.StringTypes[typ] {
			return gotreesitter.WalkSkipChildren
		}
		if ctx.Spec.IdentTypes[typ] {
			if text := ctx.Text(n); text != "" {
				refs[text]++
			}
		}
		return gotreesitter.WalkContinue
	})
}

func collectSubtreeIdents(ctx *TreeContext, root *gotreesitter.Node, skipName string) []string {
	seen := map[string]bool{}
	gotreesitter.Walk(root, func(n *gotreesitter.Node, _ int) gotreesitter.WalkAction {
		typ := ctx.Type(n)
		if ctx.Spec.CommentTypes[typ] || ctx.Spec.StringTypes[typ] {
			return gotreesitter.WalkSkipChildren
		}
		if ctx.Spec.IdentTypes[typ] {
			if text := ctx.Text(n); text != "" && text != skipName {
				seen[text] = true
			}
		}
		return gotreesitter.WalkContinue
	})
	out := make([]string, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	return out
}
