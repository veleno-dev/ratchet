package lang

import (
	"path"
	"strings"

	"github.com/odvcencio/gotreesitter"
	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
)

var pyIgnoredDunders = map[string]bool{
	"__init__": true, "__new__": true, "__del__": true, "__post_init__": true,
	"__repr__": true, "__str__": true, "__bytes__": true, "__format__": true,
	"__eq__": true, "__ne__": true, "__lt__": true, "__le__": true, "__gt__": true, "__ge__": true,
	"__hash__": true, "__bool__": true, "__len__": true,
	"__enter__": true, "__exit__": true, "__aenter__": true, "__aexit__": true,
}

func pySpec() TreeSpec {
	return TreeSpec{
		Lang:         model.LangPy,
		Grammar:      func(string) string { return "python" },
		IdentTypes:   map[string]bool{"identifier": true},
		StringTypes:  map[string]bool{"string": true, "concatenated_string": true},
		NumberTypes:  map[string]bool{"integer": true, "float": true},
		CommentTypes: map[string]bool{"comment": true},
		KeywordTokens: map[string]bool{
			"def": true, "async": true, "return": true, "if": true, "elif": true, "else": true,
			"for": true, "while": true, "try": true, "except": true, "finally": true, "with": true,
			"as": true, "in": true, "not": true, "and": true, "or": true, "is": true,
			"pass": true, "break": true, "continue": true, "raise": true, "yield": true, "await": true,
			"import": true, "from": true, "class": true, "lambda": true, "assert": true, "del": true,
			"global": true, "nonlocal": true, "None": true, "True": true, "False": true,
		},
		BranchTypes: map[string]bool{
			"if_statement": true, "for_statement": true, "while_statement": true,
			"except_clause": true, "match_statement": true, "conditional_expression": true,
		},
		FlatBranchTypes:    map[string]bool{"elif_clause": true, "else_clause": true},
		BoolOpType:         "boolean_operator",
		BoolOpTokens:       map[string]bool{"and": true, "or": true},
		TernaryType:        "conditional_expression",
		TernaryKeySuffix:   "ternary",
		StmtContainerTypes: map[string]bool{"module": true, "block": true},
		SemicolonKeySuffix: "semicolon",
		ExtractFile:        extractPyFile,
		InspectQuality:     inspectPyQuality,
	}
}

func extractPyResult(files []model.SourceFile, cfg config.Config) Result {
	return newTreeAnalyzer(pySpec()).Analyze(files, cfg)
}

type pyExtractState struct {
	ctx          *TreeContext
	fact         *model.FileFact
	funcs        []TreeFunc
	nestedCounts map[*gotreesitter.Node]int
}

func extractPyFile(ctx *TreeContext, fact *model.FileFact) []TreeFunc {
	state := &pyExtractState{
		ctx:          ctx,
		fact:         fact,
		nestedCounts: map[*gotreesitter.Node]int{},
	}
	state.walk(ctx.Tree.RootNode(), "", nil)
	for i := range state.funcs {
		state.funcs[i].NestedCount = state.nestedCounts[state.funcs[i].Node]
	}
	markPyDecorators(state.funcs)
	return state.funcs
}

func (s *pyExtractState) walk(n *gotreesitter.Node, className string, parentFunc *gotreesitter.Node) {
	if n == nil {
		return
	}
	switch s.ctx.Type(n) {
	case "import_statement":
		recordPyImportStmt(s.ctx, n, s.fact)
	case "import_from_statement":
		recordPyImportFromStmt(s.ctx, n, s.fact)
	case "class_definition":
		s.walkClass(n)
	case "function_definition":
		s.walkFunc(n, className, parentFunc)
	default:
		s.walkChildren(n, className, parentFunc)
	}
}

func (s *pyExtractState) walkChildren(n *gotreesitter.Node, className string, parentFunc *gotreesitter.Node) {
	if n == nil {
		return
	}
	for i := 0; i < n.NamedChildCount(); i++ {
		s.walk(n.NamedChild(i), className, parentFunc)
	}
}

func (s *pyExtractState) walkClass(n *gotreesitter.Node) {
	tf, body := extractPyClass(s.ctx, n)
	if tf.Name == "" {
		return
	}
	s.fact.Types = append(s.fact.Types, tf)
	s.walkChildren(body, tf.Name, nil)
}

func (s *pyExtractState) walkFunc(n *gotreesitter.Node, className string, parentFunc *gotreesitter.Node) {
	fn := buildPyFunc(s.ctx, n, className, parentFunc)
	if parentFunc != nil {
		s.nestedCounts[parentFunc]++
	}
	s.funcs = append(s.funcs, fn)
	s.walkChildren(fn.Body, className, n)
}

func recordPyImportStmt(ctx *TreeContext, n *gotreesitter.Node, fact *model.FileFact) {
	for i := 0; i < n.NamedChildCount(); i++ {
		child := n.NamedChild(i)
		mod := ""
		switch ctx.Type(child) {
		case "dotted_name":
			mod = ctx.Text(child)
		case "aliased_import":
			mod = ctx.Text(ctx.Field(child, "name"))
		}
		if mod != "" {
			fact.RawImports = append(fact.RawImports, mod)
			fact.Imports = append(fact.Imports, resolvePyImport(ctx.Dir, mod))
		}
	}
}

func recordPyImportFromStmt(ctx *TreeContext, n *gotreesitter.Node, fact *model.FileFact) {
	modNode := ctx.Field(n, "module_name")
	if modNode == nil {
		return
	}
	mod := strings.TrimSpace(ctx.Text(modNode))
	if mod == "" {
		return
	}
	fact.RawImports = append(fact.RawImports, mod)
	fact.Imports = append(fact.Imports, resolvePyImport(ctx.Dir, mod))
}

func resolvePyImport(dir, mod string) string {
	if !strings.HasPrefix(mod, ".") {
		return strings.ReplaceAll(mod, ".", "/")
	}
	dots := 0
	for dots < len(mod) && mod[dots] == '.' {
		dots++
	}
	base := dir
	for i := 1; i < dots; i++ {
		if base == "" || base == "." {
			base = ""
			break
		}
		base = path.Dir(base)
		if base == "." {
			base = ""
		}
	}
	rest := strings.ReplaceAll(mod[dots:], ".", "/")
	if rest == "" {
		return base
	}
	if base == "" {
		return path.Clean(rest)
	}
	return path.Clean(base + "/" + rest)
}

func extractPyClass(ctx *TreeContext, n *gotreesitter.Node) (model.TypeFact, *gotreesitter.Node) {
	name := ctx.Text(ctx.Field(n, "name"))
	body := ctx.Field(n, "body")
	if name == "" || body == nil {
		return model.TypeFact{}, nil
	}
	methodSet := map[string]bool{}
	for i := 0; i < body.NamedChildCount(); i++ {
		fnNode := unwrapDecoratedFunc(ctx, body.NamedChild(i))
		if fnNode == nil {
			continue
		}
		m := ctx.Text(ctx.Field(fnNode, "name"))
		if m != "" && !pyIgnoredDunders[m] {
			methodSet[m] = true
		}
	}
	methods := make([]string, 0, len(methodSet))
	for m := range methodSet {
		methods = append(methods, m)
	}
	return model.TypeFact{
		Pkg:      ctx.Dir,
		Dir:      ctx.Dir,
		Name:     name,
		Lang:     model.LangPy,
		DefFile:  ctx.File.Path,
		Files:    []string{ctx.File.Path},
		LOC:      ctx.EndLine(n) - ctx.StartLine(n) + 1,
		Methods:  methods,
		BodyRefs: collectSubtreeIdents(ctx, body, name),
	}, body
}

func unwrapDecoratedFunc(ctx *TreeContext, n *gotreesitter.Node) *gotreesitter.Node {
	if n == nil {
		return nil
	}
	if ctx.Type(n) == "function_definition" {
		return n
	}
	if ctx.Type(n) == "decorated_definition" {
		def := ctx.Field(n, "definition")
		if def != nil && ctx.Type(def) == "function_definition" {
			return def
		}
	}
	return nil
}

func buildPyFunc(ctx *TreeContext, n *gotreesitter.Node, className string, parentFunc *gotreesitter.Node) TreeFunc {
	name := ctx.Text(ctx.Field(n, "name"))
	qual := name
	if className != "" {
		qual = className + "." + name
	}
	parentName := ""
	if parentFunc != nil {
		parentName = ctx.Text(ctx.Field(parentFunc, "name"))
	}
	params, hasVar, hasKw := inspectPyParams(ctx, ctx.Field(n, "parameters"))
	return TreeFunc{
		Name:        name,
		Scope:       ctx.Dir,
		QualName:    qual,
		ClassName:   className,
		ParentName:  parentName,
		Node:        n,
		Body:        ctx.Field(n, "body"),
		Line:        ctx.StartLine(n),
		EndLine:     ctx.EndLine(n),
		Params:      params,
		IsTopLevel:  parentFunc == nil && className == "",
		IsDecorator: isPyDecoratorFunc(ctx, n, name),
		HasVarArgs:  hasVar,
		HasKwArgs:   hasKw,
	}
}

func inspectPyParams(ctx *TreeContext, params *gotreesitter.Node) (count int, hasUntypedVar, hasUntypedKw bool) {
	if params == nil {
		return 0, false, false
	}
	for i := 0; i < params.NamedChildCount(); i++ {
		p := params.NamedChild(i)
		typ := ctx.Type(p)
		if ctx.Spec.CommentTypes[typ] || typ == "positional_separator" || typ == "keyword_separator" {
			continue
		}
		if i == 0 && (ctx.Text(p) == "self" || ctx.Text(p) == "cls") {
			continue
		}
		count++
		if typ == "list_splat_pattern" {
			hasUntypedVar = true
		} else if typ == "dictionary_splat_pattern" {
			hasUntypedKw = true
		}
	}
	return count, hasUntypedVar, hasUntypedKw
}

func isPyDecoratorFunc(ctx *TreeContext, fnNode *gotreesitter.Node, name string) bool {
	lower := strings.ToLower(name)
	if lower == "wrapper" || lower == "decorator" || strings.HasSuffix(lower, "_decorator") {
		return true
	}
	if parent := fnNode.Parent(); parent != nil && ctx.Type(parent) == "decorated_definition" {
		for i := 0; i < parent.NamedChildCount(); i++ {
			ch := parent.NamedChild(i)
			if ctx.Type(ch) == "decorator" && strings.Contains(ctx.Text(ch), "wraps") {
				return true
			}
		}
	}
	return false
}

func markPyDecorators(funcs []TreeFunc) {
	byName := map[string]int{}
	for i, fn := range funcs {
		byName[fn.Name] = i
	}
	for i := range funcs {
		if funcs[i].IsDecorator && funcs[i].ParentName != "" {
			if pIdx, ok := byName[funcs[i].ParentName]; ok {
				funcs[pIdx].IsDecorator = true
			}
		}
	}
	for i := range funcs {
		if funcs[i].ParentName != "" {
			if pIdx, ok := byName[funcs[i].ParentName]; ok && funcs[pIdx].IsDecorator {
				funcs[i].IsDecorator = true
			}
		}
	}
}
