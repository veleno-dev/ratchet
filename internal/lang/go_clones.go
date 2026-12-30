package lang

import "go/ast"

func extractGoClones(parsed []goParsedFile, res *GoResult) {
	for _, pf := range parsed {
		if pf.isTest {
			continue
		}
		for _, decl := range pf.ast.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			emitFuncCloneBlocks(pf, fd.Body, &res.cloneBlocks)
		}
	}
}

func emitFuncCloneBlocks(pf goParsedFile, body *ast.BlockStmt, out *[]cloneBlock) {
	stmts := body.List
	if len(stmts) == 0 {
		return
	}
	spans := make([]stmtTokenSpan, len(stmts))
	for i, stmt := range stmts {
		var tokens []string
		appendStmtTokens(stmt, &tokens)
		spans[i] = stmtTokenSpan{
			line:    pf.fset.Position(stmt.Pos()).Line,
			endLine: pf.fset.Position(stmt.End()).Line,
			tokens:  tokens,
		}
	}
	appendCloneSpans(pf.relPath, pf.fset.Position(body.Pos()).Line, pf.fset.Position(body.End()).Line, spans, out)
}

func appendStmtTokens(stmt ast.Stmt, out *[]string) {
	if stmt == nil {
		return
	}
	switch s := stmt.(type) {
	case *ast.BlockStmt:
		*out = append(*out, "BLK")
		appendStmtList(s.List, out)
		*out = append(*out, "END_BLK")
	case *ast.IfStmt:
		*out = append(*out, "IF")
		appendStmtTokens(s.Init, out)
		appendExprTokens(s.Cond, out)
		appendStmtList([]ast.Stmt{s.Body, s.Else}, out)
	case *ast.ForStmt:
		*out = append(*out, "FOR")
		appendStmtTokens(s.Init, out)
		appendExprTokens(s.Cond, out)
		appendStmtList([]ast.Stmt{s.Post, s.Body}, out)
	case *ast.RangeStmt:
		*out = append(*out, "RANGE")
		appendExprList([]ast.Expr{s.Key, s.Value, s.X}, out)
		appendStmtTokens(s.Body, out)
	case *ast.SwitchStmt:
		*out = append(*out, "SW")
		appendStmtTokens(s.Init, out)
		appendExprTokens(s.Tag, out)
		appendStmtTokens(s.Body, out)
		*out = append(*out, "END_SW")
	case *ast.TypeSwitchStmt:
		*out = append(*out, "TSW")
		appendStmtList([]ast.Stmt{s.Init, s.Assign, s.Body}, out)
		*out = append(*out, "END_SW")
	case *ast.SelectStmt:
		*out = append(*out, "SELECT")
		appendStmtTokens(s.Body, out)
	case *ast.CaseClause:
		*out = append(*out, "CASE")
		appendExprList(s.List, out)
		appendStmtList(s.Body, out)
	case *ast.CommClause:
		*out = append(*out, "COMM")
		appendStmtTokens(s.Comm, out)
		appendStmtList(s.Body, out)
	default:
		appendSimpleStmtTokens(stmt, out)
	}
}

func appendStmtList(stmts []ast.Stmt, out *[]string) {
	for _, stmt := range stmts {
		appendStmtTokens(stmt, out)
	}
}

func appendSimpleStmtTokens(stmt ast.Stmt, out *[]string) {
	switch s := stmt.(type) {
	case *ast.AssignStmt:
		*out = append(*out, "ASS:"+s.Tok.String())
		appendExprList(s.Lhs, out)
		appendExprList(s.Rhs, out)
	case *ast.ReturnStmt:
		*out = append(*out, "RET")
		appendExprList(s.Results, out)
	case *ast.ExprStmt:
		appendExprTokens(s.X, out)
	case *ast.DeferStmt:
		*out = append(*out, "DEFER")
		appendExprTokens(s.Call, out)
	case *ast.GoStmt:
		*out = append(*out, "GO")
		appendExprTokens(s.Call, out)
	case *ast.SendStmt:
		*out = append(*out, "SEND")
		appendExprList([]ast.Expr{s.Chan, s.Value}, out)
	case *ast.IncDecStmt:
		*out = append(*out, "INCDEC:"+s.Tok.String())
		appendExprTokens(s.X, out)
	case *ast.BranchStmt:
		*out = append(*out, "BR:"+s.Tok.String())
	case *ast.LabeledStmt:
		*out = append(*out, "LABEL")
		appendStmtTokens(s.Stmt, out)
	case *ast.DeclStmt:
		*out = append(*out, "DECL")
		appendDeclTokens(s.Decl, out)
	}
}

func appendDeclTokens(decl ast.Decl, out *[]string) {
	gd, ok := decl.(*ast.GenDecl)
	if !ok {
		return
	}
	for _, spec := range gd.Specs {
		vs, ok := spec.(*ast.ValueSpec)
		if !ok {
			continue
		}
		appendExprList(identExprs(vs.Names), out)
		appendExprTokens(vs.Type, out)
		appendExprList(vs.Values, out)
	}
}

func identExprs(idents []*ast.Ident) []ast.Expr {
	exprs := make([]ast.Expr, len(idents))
	for i, id := range idents {
		exprs[i] = id
	}
	return exprs
}

func appendExprList(exprs []ast.Expr, out *[]string) {
	for _, expr := range exprs {
		appendExprTokens(expr, out)
	}
}

func appendExprTokens(expr ast.Expr, out *[]string) {
	if expr == nil {
		return
	}
	switch e := expr.(type) {
	case *ast.Ident:
		*out = append(*out, "ID")
	case *ast.BasicLit:
		*out = append(*out, "LIT")
	case *ast.BinaryExpr:
		*out = append(*out, "BIN:"+e.Op.String())
		appendExprList([]ast.Expr{e.X, e.Y}, out)
	case *ast.UnaryExpr:
		*out = append(*out, "UN:"+e.Op.String())
		appendExprTokens(e.X, out)
	case *ast.CallExpr:
		*out = append(*out, "CALL")
		appendExprTokens(e.Fun, out)
		appendExprList(e.Args, out)
		*out = append(*out, "END_CALL")
	case *ast.SelectorExpr:
		*out = append(*out, "SEL:"+e.Sel.Name)
		appendExprTokens(e.X, out)
	case *ast.IndexExpr:
		*out = append(*out, "IDX")
		appendExprList([]ast.Expr{e.X, e.Index}, out)
	case *ast.IndexListExpr:
		*out = append(*out, "IDX")
		appendExprTokens(e.X, out)
		appendExprList(e.Indices, out)
	case *ast.SliceExpr:
		*out = append(*out, "SLICE")
		appendExprList([]ast.Expr{e.X, e.Low, e.High, e.Max}, out)
	case *ast.TypeAssertExpr:
		*out = append(*out, "ASSERT")
		appendExprList([]ast.Expr{e.X, e.Type}, out)
	default:
		appendCompositeExprTokens(expr, out)
	}
}

func appendCompositeExprTokens(expr ast.Expr, out *[]string) {
	switch e := expr.(type) {
	case *ast.CompositeLit:
		*out = append(*out, "COMP")
		appendExprTokens(e.Type, out)
		appendExprList(e.Elts, out)
	case *ast.KeyValueExpr:
		*out = append(*out, "KV")
		appendExprList([]ast.Expr{e.Key, e.Value}, out)
	case *ast.StarExpr:
		*out = append(*out, "STAR")
		appendExprTokens(e.X, out)
	case *ast.ParenExpr:
		appendExprTokens(e.X, out)
	case *ast.FuncLit:
		*out = append(*out, "FUNC")
		appendStmtTokens(e.Body, out)
	case *ast.ArrayType:
		*out = append(*out, "ARR")
		appendExprList([]ast.Expr{e.Len, e.Elt}, out)
	case *ast.MapType:
		*out = append(*out, "MAP")
		appendExprList([]ast.Expr{e.Key, e.Value}, out)
	case *ast.ChanType:
		*out = append(*out, "CHAN")
		appendExprTokens(e.Value, out)
	}
}
