package lang

import (
	"fmt"
	"go/ast"
	"go/token"
	"strings"
	"unicode"

	"github.com/veleno-dev/ratchet/internal/model"
)

func computeGoFuncMetric(pf goParsedFile, fd *ast.FuncDecl, scope, recvType, recvIdent string) model.FuncMetric {
	start := pf.fset.Position(fd.Pos()).Line
	end := pf.fset.Position(fd.End()).Line
	return model.FuncMetric{
		Key:       scope + "." + fd.Name.Name,
		File:      pf.relPath,
		Line:      start,
		Name:      fd.Name.Name,
		LOC:       end - start + 1,
		Params:    countFuncParams(fd.Type.Params),
		Cognitive: computeCognitive(fd.Name.Name, recvType != "", recvIdent, fd.Body),
	}
}

func countFuncParams(params *ast.FieldList) int {
	if params == nil {
		return 0
	}
	count := 0
	for _, field := range params.List {
		if len(field.Names) == 0 {
			count++
		} else {
			count += len(field.Names)
		}
	}
	return count
}

type cognitiveWalker struct {
	funcName  string
	isMethod  bool
	recvIdent string
	total     int
	nesting   int
}

func computeCognitive(funcName string, isMethod bool, recvIdent string, body *ast.BlockStmt) int {
	walker := &cognitiveWalker{
		funcName:  funcName,
		isMethod:  isMethod,
		recvIdent: recvIdent,
	}
	walker.walkBlock(body)
	return walker.total
}

func (w *cognitiveWalker) walkBlock(block *ast.BlockStmt) {
	if block == nil {
		return
	}
	for _, stmt := range block.List {
		w.walkStmt(stmt)
	}
}

func (w *cognitiveWalker) walkStmt(stmt ast.Stmt) {
	if stmt == nil {
		return
	}
	switch s := stmt.(type) {
	case *ast.IfStmt:
		w.walkIf(s, false)
	case *ast.ForStmt:
		w.total += 1 + w.nesting
		w.walkStmt(s.Init)
		w.walkExpr(s.Cond)
		w.walkStmt(s.Post)
		w.walkNestedBlock(s.Body)
	case *ast.RangeStmt:
		w.total += 1 + w.nesting
		w.walkExpr(s.X)
		w.walkNestedBlock(s.Body)
	case *ast.SwitchStmt:
		w.total += 1 + w.nesting
		w.walkStmt(s.Init)
		w.walkExpr(s.Tag)
		w.walkNestedBlock(s.Body)
	case *ast.TypeSwitchStmt:
		w.total += 1 + w.nesting
		w.walkStmt(s.Init)
		w.walkStmt(s.Assign)
		w.walkNestedBlock(s.Body)
	case *ast.SelectStmt:
		w.total += 1 + w.nesting
		w.walkNestedBlock(s.Body)
	case *ast.CaseClause:
		for _, expr := range s.List {
			w.walkExpr(expr)
		}
		for _, sub := range s.Body {
			w.walkStmt(sub)
		}
	case *ast.CommClause:
		w.walkStmt(s.Comm)
		for _, sub := range s.Body {
			w.walkStmt(sub)
		}
	case *ast.BranchStmt:
		if s.Tok == token.GOTO || ((s.Tok == token.BREAK || s.Tok == token.CONTINUE) && s.Label != nil) {
			w.total++
		}
	case *ast.LabeledStmt:
		w.walkStmt(s.Stmt)
	case *ast.BlockStmt:
		w.walkBlock(s)
	case *ast.ExprStmt:
		w.walkExpr(s.X)
	case *ast.AssignStmt:
		for _, expr := range s.Lhs {
			w.walkExpr(expr)
		}
		for _, expr := range s.Rhs {
			w.walkExpr(expr)
		}
	case *ast.ReturnStmt:
		for _, expr := range s.Results {
			w.walkExpr(expr)
		}
	case *ast.DeferStmt:
		w.walkExpr(s.Call)
	case *ast.GoStmt:
		w.walkExpr(s.Call)
	case *ast.SendStmt:
		w.walkExpr(s.Chan)
		w.walkExpr(s.Value)
	case *ast.DeclStmt:
		w.walkDecl(s.Decl)
	}
}

func (w *cognitiveWalker) walkIf(stmt *ast.IfStmt, isElseIf bool) {
	if isElseIf {
		w.total++
	} else {
		w.total += 1 + w.nesting
	}
	w.walkStmt(stmt.Init)
	w.walkExpr(stmt.Cond)
	w.walkNestedBlock(stmt.Body)
	if stmt.Else == nil {
		return
	}
	if elseIf, ok := stmt.Else.(*ast.IfStmt); ok {
		w.walkIf(elseIf, true)
		return
	}
	w.total++
	w.walkNestedBlock(stmt.Else.(*ast.BlockStmt))
}

func (w *cognitiveWalker) walkNestedBlock(block *ast.BlockStmt) {
	w.nesting++
	w.walkBlock(block)
	w.nesting--
}

func (w *cognitiveWalker) walkDecl(decl ast.Decl) {
	gen, ok := decl.(*ast.GenDecl)
	if !ok {
		return
	}
	for _, spec := range gen.Specs {
		vs, ok := spec.(*ast.ValueSpec)
		if !ok {
			continue
		}
		for _, expr := range vs.Values {
			w.walkExpr(expr)
		}
	}
}

func (w *cognitiveWalker) walkExpr(expr ast.Expr) {
	if expr == nil {
		return
	}
	if bin, ok := expr.(*ast.BinaryExpr); ok && (bin.Op == token.LAND || bin.Op == token.LOR) {
		var lastOp token.Token
		w.walkBoolSeq(bin, &lastOp)
		return
	}
	ast.Inspect(expr, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.BinaryExpr:
			if n.Op == token.LAND || n.Op == token.LOR {
				var lastOp token.Token
				w.walkBoolSeq(n, &lastOp)
				return false
			}
		case *ast.FuncLit:
			w.walkNestedBlock(n.Body)
			return false
		case *ast.CallExpr:
			if w.isDirectRecursion(n) {
				w.total++
			}
		}
		return true
	})
}

func (w *cognitiveWalker) walkBoolSeq(expr ast.Expr, lastOp *token.Token) {
	for {
		paren, ok := expr.(*ast.ParenExpr)
		if !ok {
			break
		}
		expr = paren.X
	}
	bin, ok := expr.(*ast.BinaryExpr)
	if !ok || (bin.Op != token.LAND && bin.Op != token.LOR) {
		w.walkExpr(expr)
		return
	}
	w.walkBoolSeq(bin.X, lastOp)
	if *lastOp != bin.Op {
		w.total++
		*lastOp = bin.Op
	}
	w.walkBoolSeq(bin.Y, lastOp)
}

func (w *cognitiveWalker) isDirectRecursion(call *ast.CallExpr) bool {
	if w.isMethod {
		if w.recvIdent == "" {
			return false
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != w.funcName {
			return false
		}
		recv, ok := sel.X.(*ast.Ident)
		return ok && recv.Name == w.recvIdent
	}
	id, ok := call.Fun.(*ast.Ident)
	return ok && id.Name == w.funcName
}

func extractTelescopingWrappers(funcsByScope map[string]map[string]funcScopeEntry, res *GoResult) {
	for scope, entries := range funcsByScope {
		for name, entry := range entries {
			if entry.decl.Body == nil {
				continue
			}
			base, ok := matchingWithBase(name, entries)
			if !ok || !callsBaseOrSibling(entry, base, entries) {
				continue
			}
			key := scope + "." + name
			res.QualityFindings = append(res.QualityFindings, model.QualityFinding{
				Rule:    "telescoping-wrapper",
				Key:     key,
				Target:  key,
				File:    entry.file.relPath,
				Line:    entry.file.fset.Position(entry.decl.Pos()).Line,
				Message: fmt.Sprintf("%s wraps %s with a telescoping With* suffix", name, base),
				Fix:     fmt.Sprintf("Update %s's signature or pass an Options struct instead of wrapping it with %s.", base, name),
			})
		}
	}
}

func matchingWithBase(name string, entries map[string]funcScopeEntry) (string, bool) {
	searchFrom := 0
	for {
		idx := strings.Index(name[searchFrom:], "With")
		if idx < 0 {
			return "", false
		}
		pos := searchFrom + idx
		after := pos + len("With")
		if pos > 0 && after < len(name) && unicode.IsUpper(rune(name[after])) {
			base := name[:pos]
			if _, exists := entries[base]; exists {
				return base, true
			}
		}
		searchFrom = after
	}
}

func callsBaseOrSibling(entry funcScopeEntry, base string, entries map[string]funcScopeEntry) bool {
	isMethod := entry.decl.Recv != nil && len(entry.decl.Recv.List) > 0
	prefix := base + "With"
	found := false
	ast.Inspect(entry.decl.Body, func(node ast.Node) bool {
		if found {
			return false
		}
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		callee := matchCalleeName(call, isMethod, entry.recvIdent)
		if callee == "" || callee == entry.decl.Name.Name {
			return true
		}
		if callee == base || (strings.HasPrefix(callee, prefix) && entries[callee].decl != nil) {
			found = true
			return false
		}
		return true
	})
	return found
}

func matchCalleeName(call *ast.CallExpr, isMethod bool, recvIdent string) string {
	if !isMethod {
		if id, ok := call.Fun.(*ast.Ident); ok {
			return id.Name
		}
		return ""
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	if recvIdent != "" {
		recvID, ok := sel.X.(*ast.Ident)
		if !ok || recvID.Name != recvIdent {
			return ""
		}
	}
	return sel.Sel.Name
}
