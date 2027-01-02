package lang

import (
	"path"
	"strings"

	"github.com/odvcencio/gotreesitter"
	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
)

func tsSpec() TreeSpec {
	return TreeSpec{
		Lang: model.LangTS,
		Grammar: func(filePath string) string {
			lower := strings.ToLower(filePath)
			switch {
			case strings.HasSuffix(lower, ".tsx"), strings.HasSuffix(lower, ".jsx"):
				return "tsx"
			case strings.HasSuffix(lower, ".ts"), strings.HasSuffix(lower, ".mts"), strings.HasSuffix(lower, ".cts"):
				return "typescript"
			default:
				return "javascript"
			}
		},
		IdentTypes: map[string]bool{
			"identifier": true, "property_identifier": true, "type_identifier": true,
			"shorthand_property_identifier": true, "shorthand_property_identifier_pattern": true,
		},
		StringTypes:  map[string]bool{"string": true, "template_string": true},
		NumberTypes:  map[string]bool{"number": true},
		CommentTypes: map[string]bool{"comment": true},
		KeywordTokens: map[string]bool{
			"return": true, "if": true, "else": true, "for": true, "while": true,
			"switch": true, "case": true, "break": true, "continue": true, "try": true,
			"catch": true, "finally": true, "throw": true, "new": true, "await": true,
			"async": true, "const": true, "let": true, "var": true, "function": true,
			"class": true, "typeof": true, "instanceof": true, "in": true, "of": true,
			"true": true, "false": true, "null": true, "undefined": true, "this": true,
		},
		BranchTypes: map[string]bool{
			"if_statement": true, "for_statement": true, "for_in_statement": true,
			"while_statement": true, "do_statement": true, "switch_statement": true,
			"catch_clause": true, "ternary_expression": true,
		},
		ElseClauseType:     "else_clause",
		IfStmtType:         "if_statement",
		BoolOpType:         "binary_expression",
		BoolOpTokens:       map[string]bool{"&&": true, "||": true, "??": true},
		TernaryType:        "ternary_expression",
		TernaryKeySuffix:   "nested-ternary",
		StmtContainerTypes: map[string]bool{"program": true, "statement_block": true, "switch_case": true, "switch_default": true},
		SemicolonKeySuffix: "semicolon",
		ExtractFile:        extractTSFile,
		InspectQuality:     inspectTSQuality,
	}
}

func extractTSResult(files []model.SourceFile, cfg config.Config) Result {
	return newTreeAnalyzer(tsSpec()).Analyze(files, cfg)
}

func extractTSFile(ctx *TreeContext, fact *model.FileFact) []TreeFunc {
	var funcs []TreeFunc
	gotreesitter.Walk(ctx.Tree.RootNode(), func(n *gotreesitter.Node, _ int) gotreesitter.WalkAction {
		visitTSNode(ctx, n, fact, &funcs)
		return gotreesitter.WalkContinue
	})
	return funcs
}

func visitTSNode(ctx *TreeContext, n *gotreesitter.Node, fact *model.FileFact, funcs *[]TreeFunc) {
	switch ctx.Type(n) {
	case "import_statement", "export_statement":
		if srcNode := ctx.Field(n, "source"); srcNode != nil {
			addTSImport(fact, ctx.Dir, unquoteTSString(ctx.Text(srcNode)))
		}
	case "call_expression":
		if spec, ok := tsRequireSpec(ctx, n); ok {
			addTSImport(fact, ctx.Dir, spec)
		}
	case "class_declaration", "class":
		if tf, ok := extractTSClass(ctx, n); ok {
			fact.Types = append(fact.Types, tf)
		}
	case "function_declaration":
		if fn, ok := buildTSNamedFunc(ctx, n, ctx.Field(n, "name"), ""); ok {
			*funcs = append(*funcs, fn)
		}
	case "method_definition":
		if fn, ok := buildTSMethodFunc(ctx, n); ok {
			*funcs = append(*funcs, fn)
		}
	case "variable_declarator":
		if fn, ok := buildTSVarFunc(ctx, n); ok {
			*funcs = append(*funcs, fn)
		}
	}
}

func tsRequireSpec(ctx *TreeContext, call *gotreesitter.Node) (string, bool) {
	fnNode := ctx.Field(call, "function")
	if fnNode == nil || ctx.Text(fnNode) != "require" {
		return "", false
	}
	args := ctx.Field(call, "arguments")
	if args == nil || args.NamedChildCount() != 1 {
		return "", false
	}
	arg := args.NamedChild(0)
	if ctx.Type(arg) != "string" {
		return "", false
	}
	return unquoteTSString(ctx.Text(arg)), true
}

func unquoteTSString(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) >= 2 && (trimmed[0] == '"' || trimmed[0] == '\'' || trimmed[0] == '`') {
		return trimmed[1 : len(trimmed)-1]
	}
	return trimmed
}

func addTSImport(fact *model.FileFact, dir, spec string) {
	if spec == "" {
		return
	}
	fact.RawImports = append(fact.RawImports, spec)
	if strings.HasPrefix(spec, "./") || strings.HasPrefix(spec, "../") {
		resolved := path.Clean(path.Join(dir, spec))
		for _, ext := range []string{".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs"} {
			resolved = strings.TrimSuffix(resolved, ext)
		}
		fact.Imports = append(fact.Imports, resolved)
		return
	}
	fact.Imports = append(fact.Imports, spec)
}

func extractTSClass(ctx *TreeContext, n *gotreesitter.Node) (model.TypeFact, bool) {
	nameNode := ctx.Field(n, "name")
	bodyNode := ctx.Field(n, "body")
	if nameNode == nil || bodyNode == nil {
		return model.TypeFact{}, false
	}
	name := ctx.Text(nameNode)
	methodSet := map[string]bool{}
	for i := 0; i < bodyNode.NamedChildCount(); i++ {
		if m := tsClassMemberMethod(ctx, bodyNode.NamedChild(i)); m != "" {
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
		Lang:     model.LangTS,
		DefFile:  ctx.File.Path,
		Files:    []string{ctx.File.Path},
		LOC:      ctx.EndLine(n) - ctx.StartLine(n) + 1,
		Methods:  methods,
		BodyRefs: collectSubtreeIdents(ctx, bodyNode, name),
	}, true
}

func tsClassMemberMethod(ctx *TreeContext, member *gotreesitter.Node) string {
	switch ctx.Type(member) {
	case "method_definition":
		if m := ctx.Text(ctx.Field(member, "name")); m != "" && m != "constructor" {
			return m
		}
	case "public_field_definition", "field_definition":
		val := ctx.Field(member, "value")
		if val == nil {
			return ""
		}
		vType := ctx.Type(val)
		if vType == "arrow_function" || vType == "function_expression" {
			if m := ctx.Text(ctx.Field(member, "name")); m != "" && m != "constructor" {
				return m
			}
		}
	}
	return ""
}

func buildTSNamedFunc(ctx *TreeContext, n, nameNode *gotreesitter.Node, className string) (TreeFunc, bool) {
	if nameNode == nil {
		return TreeFunc{}, false
	}
	name := ctx.Text(nameNode)
	if name == "" {
		return TreeFunc{}, false
	}
	return TreeFunc{
		Name:       name,
		Scope:      ctx.Dir,
		ClassName:  className,
		Node:       n,
		Body:       ctx.Field(n, "body"),
		Line:       ctx.StartLine(n),
		EndLine:    ctx.EndLine(n),
		Params:     countTSParams(ctx, ctx.Field(n, "parameters")),
		IsTopLevel: isTSTopLevel(ctx, n),
	}, true
}

func buildTSMethodFunc(ctx *TreeContext, n *gotreesitter.Node) (TreeFunc, bool) {
	nameNode := ctx.Field(n, "name")
	if nameNode == nil || ctx.Text(nameNode) == "constructor" {
		return TreeFunc{}, false
	}
	className := ""
	for p := n.Parent(); p != nil; p = p.Parent() {
		if ctx.Type(p) == "class_declaration" || ctx.Type(p) == "class" {
			className = ctx.Text(ctx.Field(p, "name"))
			break
		}
	}
	fn, ok := buildTSNamedFunc(ctx, n, nameNode, className)
	if ok {
		fn.IsTopLevel = false
	}
	return fn, ok
}

func buildTSVarFunc(ctx *TreeContext, decl *gotreesitter.Node) (TreeFunc, bool) {
	nameNode := ctx.Field(decl, "name")
	valNode := ctx.Field(decl, "value")
	if nameNode == nil || valNode == nil || ctx.Type(nameNode) != "identifier" {
		return TreeFunc{}, false
	}
	vType := ctx.Type(valNode)
	if vType != "arrow_function" && vType != "function_expression" {
		return TreeFunc{}, false
	}
	params := countTSParams(ctx, ctx.Field(valNode, "parameters"))
	if params == 0 && ctx.Field(valNode, "parameter") != nil {
		params = 1
	}
	return TreeFunc{
		Name:       ctx.Text(nameNode),
		Scope:      ctx.Dir,
		Node:       valNode,
		Body:       ctx.Field(valNode, "body"),
		Line:       ctx.StartLine(valNode),
		EndLine:    ctx.EndLine(valNode),
		Params:     params,
		IsTopLevel: isTSTopLevel(ctx, decl),
	}, true
}

func countTSParams(ctx *TreeContext, params *gotreesitter.Node) int {
	if params == nil {
		return 0
	}
	count := 0
	for i := 0; i < params.NamedChildCount(); i++ {
		if !ctx.Spec.CommentTypes[ctx.Type(params.NamedChild(i))] {
			count++
		}
	}
	return count
}

func isTSTopLevel(ctx *TreeContext, n *gotreesitter.Node) bool {
	for cur := n.Parent(); cur != nil; cur = cur.Parent() {
		switch ctx.Type(cur) {
		case "program":
			return true
		case "export_statement", "lexical_declaration", "variable_declaration":
			continue
		default:
			return false
		}
	}
	return false
}
