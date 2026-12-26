package lang

import (
	"fmt"
	"go/ast"
	"go/token"
	"strings"

	"github.com/veleno-dev/ratchet/internal/model"
)

var forbiddenTypeSuffixes = []string{"Iface", "Interface", "Impl", "Helper", "Util"}

var exemptVowellessNames = map[string]bool{
	"db": true, "fs": true, "gc": true, "id": true, "md": true, "sql": true, "xml": true,
	"csv": true, "svg": true, "png": true, "pdf": true, "rpc": true, "grpc": true, "tls": true,
	"ssl": true, "ssh": true, "dns": true, "jwt": true, "http": true, "html": true, "css": true,
	"ws": true, "tx": true, "ts": true, "gd": true, "tcp": true, "udp": true, "smtp": true,
	"ftp": true, "ttl": true, "pid": true, "tz": true, "ms": true, "ns": true,
}

type funcScopeEntry struct {
	file      goParsedFile
	decl      *ast.FuncDecl
	scope     string
	recvIdent string
}

func extractGoQuality(parsed []goParsedFile, res *GoResult) {
	funcsByScope := map[string]map[string]funcScopeEntry{}

	for _, pf := range parsed {
		if pf.isTest {
			extractGoTestFuncs(pf, res)
			continue
		}
		extractGoTypeSuffixes(pf, res)
		for _, decl := range pf.ast.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			recvType, recvIdent := funcRecvInfo(fd)
			scope := pf.pkgPath
			funcKey := fd.Name.Name
			if recvType != "" {
				scope = pf.pkgPath + "." + recvType
				funcKey = recvType + "." + fd.Name.Name
			}
			if funcsByScope[scope] == nil {
				funcsByScope[scope] = map[string]funcScopeEntry{}
			}
			funcsByScope[scope][fd.Name.Name] = funcScopeEntry{
				file:      pf,
				decl:      fd,
				scope:     scope,
				recvIdent: recvIdent,
			}
			extractGoVowellessFunc(pf, fd, scope, res)
			if fd.Body != nil {
				inspectFuncCodeGolf(pf, fd, funcKey, res)
				res.FuncMetrics = append(res.FuncMetrics, computeGoFuncMetric(pf, fd, scope, recvType, recvIdent))
			}
		}
	}

	extractTelescopingWrappers(funcsByScope, res)
}

func funcRecvInfo(fd *ast.FuncDecl) (typeName, identName string) {
	if fd.Recv == nil || len(fd.Recv.List) == 0 {
		return "", ""
	}
	field := fd.Recv.List[0]
	typeName = recvTypeName(field.Type)
	if len(field.Names) > 0 {
		identName = field.Names[0].Name
	}
	return typeName, identName
}

func extractGoTestFuncs(pf goParsedFile, res *GoResult) {
	for _, decl := range pf.ast.Decls {
		fd, ok := decl.(*ast.FuncDecl)
		if !ok || fd.Recv != nil {
			continue
		}
		name := fd.Name.Name
		if !strings.HasPrefix(name, "Test") || len(name) <= len("Test") || name == "TestMain" {
			continue
		}
		res.FuncMetrics = append(res.FuncMetrics, model.FuncMetric{
			Key:    pf.pkgPath + "." + name,
			File:   pf.relPath,
			Line:   pf.fset.Position(fd.Pos()).Line,
			Name:   name,
			IsTest: true,
		})
	}
}

func extractGoTypeSuffixes(pf goParsedFile, res *GoResult) {
	for _, decl := range pf.ast.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.TYPE {
			continue
		}
		for _, spec := range gen.Specs {
			tspec, ok := spec.(*ast.TypeSpec)
			if !ok {
				continue
			}
			checkTypeSuffix(pf, tspec, res)
			if st, ok := tspec.Type.(*ast.StructType); ok && st.Fields != nil {
				checkStructJSONFields(pf, tspec.Name.Name, st, res)
			}
		}
	}
}

func checkTypeSuffix(pf goParsedFile, tspec *ast.TypeSpec, res *GoResult) {
	typeName := tspec.Name.Name
	for _, suffix := range forbiddenTypeSuffixes {
		if len(typeName) > len(suffix) && strings.HasSuffix(typeName, suffix) {
			key := pf.pkgPath + "." + typeName
			res.QualityFindings = append(res.QualityFindings, model.QualityFinding{
				Rule:    "forbidden-suffix",
				Key:     key,
				Target:  key,
				File:    pf.relPath,
				Line:    pf.fset.Position(tspec.Pos()).Line,
				Message: fmt.Sprintf("type %s has forbidden suffix %q", typeName, suffix),
				Fix:     fmt.Sprintf("Rename %s without the %s suffix to describe its role.", typeName, suffix),
			})
			return
		}
	}
}

func checkStructJSONFields(pf goParsedFile, typeName string, st *ast.StructType, res *GoResult) {
	for _, field := range st.Fields.List {
		for _, ident := range field.Names {
			if !ast.IsExported(ident.Name) || len(ident.Name) <= len("JSON") || !strings.HasSuffix(ident.Name, "JSON") {
				continue
			}
			key := pf.pkgPath + "." + typeName + "." + ident.Name
			res.QualityFindings = append(res.QualityFindings, model.QualityFinding{
				Rule:    "forbidden-suffix",
				Key:     key,
				Target:  key,
				File:    pf.relPath,
				Line:    pf.fset.Position(ident.Pos()).Line,
				Message: fmt.Sprintf("struct field %s.%s has encoding suffix \"JSON\"", typeName, ident.Name),
				Fix:     "Name the field after its domain concept and decode JSON at the storage boundary.",
			})
		}
	}
}

func extractGoVowellessFunc(pf goParsedFile, fd *ast.FuncDecl, scope string, res *GoResult) {
	trimmed := strings.TrimLeft(fd.Name.Name, "_")
	lower := strings.ToLower(trimmed)
	if len(lower) < 2 || len(lower) > 4 || exemptVowellessNames[lower] {
		return
	}
	for _, r := range lower {
		if r < 'a' || r > 'z' {
			return
		}
		if strings.ContainsRune("aeiouy", r) {
			return
		}
	}
	key := scope + "." + fd.Name.Name
	res.QualityFindings = append(res.QualityFindings, model.QualityFinding{
		Rule:    "code-golf",
		Key:     key,
		Target:  key,
		File:    pf.relPath,
		Line:    pf.fset.Position(fd.Pos()).Line,
		Message: fmt.Sprintf("function %s is a vowelless %d-char abbreviation", fd.Name.Name, len(lower)),
		Fix:     fmt.Sprintf("Rename %s to a clear, full English word.", fd.Name.Name),
	})
}

func inspectFuncCodeGolf(pf goParsedFile, fd *ast.FuncDecl, funcKey string, res *GoResult) {
	skipAssigns := map[*ast.AssignStmt]bool{}
	ast.Inspect(fd.Body, func(node ast.Node) bool {
		if fs, ok := node.(*ast.ForStmt); ok {
			markForAssign(fs.Init, skipAssigns)
			markForAssign(fs.Post, skipAssigns)
			return true
		}
		if idx, ok := node.(*ast.IndexExpr); ok && isBoolMapLiteral(idx.X) {
			line := pf.fset.Position(idx.Pos()).Line
			key := pf.relPath + ":" + funcKey + ":map-bool"
			res.QualityFindings = append(res.QualityFindings, model.QualityFinding{
				Rule:    "code-golf",
				Key:     key,
				Target:  key,
				File:    pf.relPath,
				Line:    line,
				Message: fmt.Sprintf("%s:%d: inline map[bool]...{...}[...] ternary hack", pf.relPath, line),
				Fix:     "Replace the map literal lookup with an explicit if/else statement or named helper.",
			})
			return true
		}
		assign, ok := node.(*ast.AssignStmt)
		if !ok || !isFlaggedMultiAssign(assign, skipAssigns) {
			return true
		}
		line := pf.fset.Position(assign.Pos()).Line
		key := pf.relPath + ":" + funcKey + ":multi-assign"
		res.QualityFindings = append(res.QualityFindings, model.QualityFinding{
			Rule:    "code-golf",
			Key:     key,
			Target:  key,
			File:    pf.relPath,
			Line:    line,
			Message: fmt.Sprintf("%s:%d: unrelated multi-assignment (%d targets)", pf.relPath, line, len(assign.Lhs)),
			Fix:     "Split unrelated assignments onto separate lines for readability.",
		})
		return true
	})
}

func markForAssign(stmt ast.Stmt, skip map[*ast.AssignStmt]bool) {
	if assign, ok := stmt.(*ast.AssignStmt); ok {
		skip[assign] = true
	}
}

func isFlaggedMultiAssign(assign *ast.AssignStmt, skip map[*ast.AssignStmt]bool) bool {
	if skip[assign] || len(assign.Lhs) != len(assign.Rhs) || len(assign.Lhs) < 2 {
		return false
	}
	if isSwapOrRecurrence(assign) {
		return false
	}
	if len(assign.Lhs) >= 3 {
		return true
	}
	// Two-target multi-assign is only flagged when LHS targets distinct selector/index
	// roots and RHS contains a function call.
	return hasDistinctCompoundLHS(assign.Lhs) && anyCallExpr(assign.Rhs)
}

func hasDistinctCompoundLHS(lhs []ast.Expr) bool {
	roots := map[string]bool{}
	hasCompound := false
	for _, expr := range lhs {
		switch node := expr.(type) {
		case *ast.SelectorExpr, *ast.IndexExpr:
			hasCompound = true
			_ = node
		}
		root := exprRoot(expr)
		if root == "" || roots[root] {
			return false
		}
		roots[root] = true
	}
	return hasCompound
}

func exprRoot(expr ast.Expr) string {
	switch node := expr.(type) {
	case *ast.Ident:
		return node.Name
	case *ast.SelectorExpr:
		return exprRoot(node.X)
	case *ast.IndexExpr:
		return exprRoot(node.X)
	default:
		return ""
	}
}

func anyCallExpr(exprs []ast.Expr) bool {
	found := false
	for _, expr := range exprs {
		ast.Inspect(expr, func(node ast.Node) bool {
			if _, ok := node.(*ast.CallExpr); ok {
				found = true
				return false
			}
			return true
		})
		if found {
			return true
		}
	}
	return false
}

func isBoolMapLiteral(expr ast.Expr) bool {
	lit, ok := expr.(*ast.CompositeLit)
	if !ok {
		return false
	}
	mapType, ok := lit.Type.(*ast.MapType)
	if !ok {
		return false
	}
	keyIdent, ok := mapType.Key.(*ast.Ident)
	return ok && keyIdent.Name == "bool"
}

func isSwapOrRecurrence(assign *ast.AssignStmt) bool {
	lhsKeys := make([]string, len(assign.Lhs))
	lhsSet := map[string]int{}
	for i, expr := range assign.Lhs {
		key := exprKey(expr)
		if key == "" {
			return false
		}
		lhsKeys[i] = key
		lhsSet[key]++
	}
	if isExactSwap(assign.Rhs, lhsSet) {
		return true
	}
	// Recurrence like `a, b = b, a+b`: at least one RHS directly copies a different LHS slot.
	for i, rhs := range assign.Rhs {
		rhsKey := exprKey(rhs)
		if rhsKey != "" && rhsKey != lhsKeys[i] && lhsSet[rhsKey] > 0 {
			return true
		}
	}
	return false
}

func isExactSwap(rhs []ast.Expr, lhsSet map[string]int) bool {
	remaining := make(map[string]int, len(lhsSet))
	for k, v := range lhsSet {
		remaining[k] = v
	}
	for _, expr := range rhs {
		key := exprKey(expr)
		if key == "" || remaining[key] == 0 {
			return false
		}
		remaining[key]--
	}
	return true
}

func exprKey(expr ast.Expr) string {
	switch node := expr.(type) {
	case *ast.Ident:
		return node.Name
	case *ast.SelectorExpr:
		prefix := exprKey(node.X)
		if prefix == "" {
			return ""
		}
		return prefix + "." + node.Sel.Name
	case *ast.IndexExpr:
		base := exprKey(node.X)
		idx := exprKey(node.Index)
		if base == "" || idx == "" {
			return ""
		}
		return base + "[" + idx + "]"
	case *ast.BasicLit:
		return node.Value
	default:
		return ""
	}
}
