package lang

import (
	"go/ast"
	"go/token"
	"path"
	"sort"
	"strings"
)

func extractGoCoupling(parsed []goParsedFile, res *GoResult) {
	if res.FileImportWeights == nil {
		res.FileImportWeights = map[string]int{}
	}
	if res.PkgFileGraph == nil {
		res.PkgFileGraph = map[string]map[string][]string{}
	}
	if res.PkgFileDecls == nil {
		res.PkgFileDecls = map[string]map[string]int{}
	}

	extractFileImportWeights(parsed, res.FileImportWeights)
	extractPkgFileGraph(parsed, res.PkgFileGraph, res.PkgFileDecls)
}

func extractFileImportWeights(parsed []goParsedFile, weights map[string]int) {
	for _, pf := range parsed {
		if pf.isTest {
			continue
		}
		aliasToImport := importAliasMap(pf.ast)
		if len(aliasToImport) == 0 {
			weights[pf.relPath] = 0
			continue
		}
		weights[pf.relPath] = countDistinctImportRefs(pf.ast, aliasToImport)
	}
}

func importAliasMap(file *ast.File) map[string]string {
	aliasToImport := map[string]string{}
	for _, imp := range file.Imports {
		importPath := strings.Trim(imp.Path.Value, `"`)
		alias := defaultImportAlias(importPath)
		if imp.Name != nil {
			if imp.Name.Name == "_" || imp.Name.Name == "." {
				continue
			}
			alias = imp.Name.Name
		}
		aliasToImport[alias] = importPath
	}
	return aliasToImport
}

func defaultImportAlias(importPath string) string {
	base := path.Base(importPath)
	if isMajorVersionSegment(base) {
		parent := path.Dir(importPath)
		if parent != "." && parent != "/" {
			return path.Base(parent)
		}
	}
	return base
}

func isMajorVersionSegment(seg string) bool {
	if len(seg) < 2 || seg[0] != 'v' {
		return false
	}
	for i := 1; i < len(seg); i++ {
		if seg[i] < '0' || seg[i] > '9' {
			return false
		}
	}
	return true
}

func countDistinctImportRefs(file *ast.File, aliasToImport map[string]string) int {
	seen := map[string]bool{}
	inspect := func(node ast.Node, locals map[string]bool) {
		ast.Inspect(node, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok || !ast.IsExported(sel.Sel.Name) {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if !ok || locals[id.Name] {
				return true
			}
			if importPath, ok := aliasToImport[id.Name]; ok {
				seen[importPath+"."+sel.Sel.Name] = true
			}
			return true
		})
	}
	for _, decl := range file.Decls {
		if fd, ok := decl.(*ast.FuncDecl); ok {
			inspect(fd, collectFuncLocals(fd))
			continue
		}
		inspect(decl, nil)
	}
	return len(seen)
}

func collectFuncLocals(fd *ast.FuncDecl) map[string]bool {
	locals := map[string]bool{}
	recordIdent := func(expr ast.Expr) {
		if id, ok := expr.(*ast.Ident); ok && id.Name != "_" {
			locals[id.Name] = true
		}
	}
	recordFieldList := func(fl *ast.FieldList) {
		if fl == nil {
			return
		}
		for _, field := range fl.List {
			for _, name := range field.Names {
				recordIdent(name)
			}
		}
	}
	recordFieldList(fd.Recv)
	if fd.Type != nil {
		recordFieldList(fd.Type.Params)
		recordFieldList(fd.Type.Results)
	}
	if fd.Body == nil {
		return locals
	}
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		recordBodyLocal(n, recordIdent, recordFieldList)
		return true
	})
	return locals
}

func recordBodyLocal(n ast.Node, recordIdent func(ast.Expr), recordFieldList func(*ast.FieldList)) {
	switch node := n.(type) {
	case *ast.AssignStmt:
		if node.Tok == token.DEFINE {
			for _, lhs := range node.Lhs {
				recordIdent(lhs)
			}
		}
	case *ast.RangeStmt:
		if node.Tok == token.DEFINE {
			recordIdent(node.Key)
			recordIdent(node.Value)
		}
	case *ast.ValueSpec:
		for _, name := range node.Names {
			recordIdent(name)
		}
	case *ast.FuncLit:
		if node.Type != nil {
			recordFieldList(node.Type.Params)
			recordFieldList(node.Type.Results)
		}
	}
}

func extractPkgFileGraph(
	parsed []goParsedFile,
	pkgGraph map[string]map[string][]string,
	pkgDecls map[string]map[string]int,
) {
	filesByPkg := map[string][]goParsedFile{}
	for _, pf := range parsed {
		if pf.isTest {
			continue
		}
		filesByPkg[pf.pkgPath] = append(filesByPkg[pf.pkgPath], pf)
	}

	for pkgPath, files := range filesByPkg {
		symbolFiles := map[string]map[string]bool{}
		decls := map[string]int{}
		adj := map[string]map[string]bool{}

		for _, pf := range files {
			decls[pf.relPath] = 0
			adj[pf.relPath] = map[string]bool{}
			collectPkgDecls(pf, symbolFiles, decls)
		}
		for _, pf := range files {
			linkFileRefs(pf, symbolFiles, adj)
		}

		pkgDecls[pkgPath] = decls
		pkgGraph[pkgPath] = normalizePkgFileGraph(adj)
	}
}

func collectPkgDecls(pf goParsedFile, symbolFiles map[string]map[string]bool, decls map[string]int) {
	record := func(name string) {
		if name == "" || name == "_" || name == "init" {
			return
		}
		if symbolFiles[name] == nil {
			symbolFiles[name] = map[string]bool{}
		}
		symbolFiles[name][pf.relPath] = true
		decls[pf.relPath]++
	}

	for _, decl := range pf.ast.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Recv != nil && len(d.Recv.List) > 0 {
				record(recvTypeName(d.Recv.List[0].Type))
			} else {
				record(d.Name.Name)
			}
		case *ast.GenDecl:
			collectGenDeclSymbols(d, record)
		}
	}
}

func collectGenDeclSymbols(gd *ast.GenDecl, record func(string)) {
	switch gd.Tok {
	case token.TYPE:
		for _, spec := range gd.Specs {
			ts := spec.(*ast.TypeSpec)
			record(ts.Name.Name)
		}
	case token.VAR, token.CONST:
		for _, spec := range gd.Specs {
			vs := spec.(*ast.ValueSpec)
			for _, name := range vs.Names {
				record(name.Name)
			}
		}
	}
}

func linkFileRefs(pf goParsedFile, symbolFiles map[string]map[string]bool, adj map[string]map[string]bool) {
	linkSymbol := func(name string) {
		targets, ok := symbolFiles[name]
		if !ok {
			return
		}
		for other := range targets {
			if other == pf.relPath {
				continue
			}
			adj[pf.relPath][other] = true
			adj[other][pf.relPath] = true
		}
	}

	inspectDecl := func(decl ast.Decl, locals map[string]bool) {
		var inspectNode func(ast.Node) bool
		inspectNode = func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.SelectorExpr:
				ast.Inspect(node.X, inspectNode)
				return false
			case *ast.KeyValueExpr:
				if _, isIdent := node.Key.(*ast.Ident); !isIdent {
					ast.Inspect(node.Key, inspectNode)
				}
				ast.Inspect(node.Value, inspectNode)
				return false
			case *ast.Ident:
				if !locals[node.Name] {
					linkSymbol(node.Name)
				}
			}
			return true
		}
		ast.Inspect(decl, inspectNode)
	}

	for _, decl := range pf.ast.Decls {
		if fd, ok := decl.(*ast.FuncDecl); ok {
			if fd.Recv != nil && len(fd.Recv.List) > 0 {
				linkSymbol(recvTypeName(fd.Recv.List[0].Type))
			}
			inspectDecl(fd, collectFuncLocals(fd))
			continue
		}
		inspectDecl(decl, nil)
	}
}

func normalizePkgFileGraph(adj map[string]map[string]bool) map[string][]string {
	out := make(map[string][]string, len(adj))
	for file, neighbors := range adj {
		if len(neighbors) == 0 {
			out[file] = nil
			continue
		}
		sorted := make([]string, 0, len(neighbors))
		for other := range neighbors {
			sorted = append(sorted, other)
		}
		sort.Strings(sorted)
		out[file] = sorted
	}
	return out
}
