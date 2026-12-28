package lang

import (
	"fmt"
	"go/ast"
	"hash/fnv"
	"sort"

	"github.com/veleno-dev/ratchet/internal/model"
)

const (
	minCloneBlockTokens = 10
	minCloneWindowStmts = 5
	maxCloneWindowStmts = 16
)

type GoCloneBlock struct {
	File    string
	Line    int
	EndLine int
	Tokens  []string
}

type cloneMatch struct {
	hash  uint64
	fileA string
	fileB string
	a     GoCloneBlock
	b     GoCloneBlock
}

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
			emitFuncCloneBlocks(pf, fd.Body, &res.CloneBlocks)
		}
	}
}

func emitFuncCloneBlocks(pf goParsedFile, body *ast.BlockStmt, out *[]GoCloneBlock) {
	stmts := body.List
	if len(stmts) == 0 {
		return
	}

	stmtTokens := make([][]string, len(stmts))
	allTokens := make([]string, 0, len(stmts)*6)
	for i, stmt := range stmts {
		var tokens []string
		appendStmtTokens(stmt, &tokens)
		stmtTokens[i] = tokens
		allTokens = append(allTokens, tokens...)
	}

	bodyStart := pf.fset.Position(body.Pos()).Line
	bodyEnd := pf.fset.Position(body.End()).Line
	if len(allTokens) >= minCloneBlockTokens {
		*out = append(*out, GoCloneBlock{
			File:    pf.relPath,
			Line:    bodyStart,
			EndLine: bodyEnd,
			Tokens:  allTokens,
		})
	}

	if len(stmts) < minCloneWindowStmts {
		return
	}

	maxWin := min(len(stmts), maxCloneWindowStmts)
	for start := 0; start <= len(stmts)-minCloneWindowStmts; start++ {
		var windowTokens []string
		limit := min(start+maxWin, len(stmts))
		for end := start; end < limit; end++ {
			windowTokens = append(windowTokens, stmtTokens[end]...)
			if end-start+1 < minCloneWindowStmts || len(windowTokens) < minCloneBlockTokens {
				continue
			}
			if start == 0 && end == len(stmts)-1 {
				continue
			}
			copied := make([]string, len(windowTokens))
			copy(copied, windowTokens)
			*out = append(*out, GoCloneBlock{
				File:    pf.relPath,
				Line:    pf.fset.Position(stmts[start].Pos()).Line,
				EndLine: pf.fset.Position(stmts[end].End()).Line,
				Tokens:  copied,
			})
		}
	}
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

func hashCloneTokens(tokens []string) uint64 {
	hasher := fnv.New64a()
	for _, tok := range tokens {
		_, _ = hasher.Write([]byte(tok))
		_, _ = hasher.Write([]byte{0})
	}
	return hasher.Sum64()
}

func DetectGoClones(blocks []GoCloneBlock, minTokens int) []model.QualityFinding {
	if minTokens <= 0 {
		return nil
	}

	buckets := map[uint64][]GoCloneBlock{}
	for _, block := range blocks {
		if len(block.Tokens) < minTokens {
			continue
		}
		h := hashCloneTokens(block.Tokens)
		buckets[h] = append(buckets[h], block)
	}

	matches := collectCloneMatches(buckets)
	accepted := dedupeCloneMatches(matches)
	if len(accepted) == 0 {
		return nil
	}

	findings := make([]model.QualityFinding, 0, len(accepted))
	for _, m := range accepted {
		findings = append(findings, model.QualityFinding{
			Rule:    "ast-clone",
			Key:     fmt.Sprintf("%016x:%s", m.hash, m.fileB),
			Target:  m.fileB,
			File:    m.fileB,
			Line:    m.b.Line,
			Message: fmt.Sprintf("%s:%d: structural AST clone (%d tokens) matches %s:%d", m.b.File, m.b.Line, len(m.b.Tokens), m.a.File, m.a.Line),
			Fix:     "Extract shared helper instead of duplicating structural logic across files.",
		})
	}

	sort.Slice(findings, func(i, j int) bool {
		if findings[i].File != findings[j].File {
			return findings[i].File < findings[j].File
		}
		if findings[i].Line != findings[j].Line {
			return findings[i].Line < findings[j].Line
		}
		return findings[i].Key < findings[j].Key
	})
	return findings
}

func collectCloneMatches(buckets map[uint64][]GoCloneBlock) []cloneMatch {
	var matches []cloneMatch
	for h, group := range buckets {
		if len(group) < 2 {
			continue
		}
		sort.Slice(group, func(i, j int) bool {
			if group[i].File != group[j].File {
				return group[i].File < group[j].File
			}
			if group[i].Line != group[j].Line {
				return group[i].Line < group[j].Line
			}
			return group[i].EndLine < group[j].EndLine
		})
		canonical := group[0]
		seenFiles := map[string]bool{canonical.File: true}
		for i := 1; i < len(group); i++ {
			if seenFiles[group[i].File] {
				continue
			}
			seenFiles[group[i].File] = true
			matches = append(matches, cloneMatch{hash: h, fileA: canonical.File, fileB: group[i].File, a: canonical, b: group[i]})
		}
	}
	return matches
}

func dedupeCloneMatches(matches []cloneMatch) []cloneMatch {
	sort.Slice(matches, func(i, j int) bool {
		if len(matches[i].b.Tokens) != len(matches[j].b.Tokens) {
			return len(matches[i].b.Tokens) > len(matches[j].b.Tokens)
		}
		spanI := blockEnd(matches[i].b) - matches[i].b.Line
		spanJ := blockEnd(matches[j].b) - matches[j].b.Line
		if spanI != spanJ {
			return spanI > spanJ
		}
		if matches[i].fileA != matches[j].fileA {
			return matches[i].fileA < matches[j].fileA
		}
		if matches[i].fileB != matches[j].fileB {
			return matches[i].fileB < matches[j].fileB
		}
		if matches[i].a.Line != matches[j].a.Line {
			return matches[i].a.Line < matches[j].a.Line
		}
		if matches[i].b.Line != matches[j].b.Line {
			return matches[i].b.Line < matches[j].b.Line
		}
		return matches[i].hash < matches[j].hash
	})

	acceptedByFile := map[string][]GoCloneBlock{}
	var result []cloneMatch

	for _, candidate := range matches {
		if blockOverlapsAny(candidate.b, acceptedByFile[candidate.fileB]) {
			continue
		}
		acceptedByFile[candidate.fileB] = append(acceptedByFile[candidate.fileB], candidate.b)
		result = append(result, candidate)
	}
	return result
}

func blockOverlapsAny(candidate GoCloneBlock, existing []GoCloneBlock) bool {
	for _, prev := range existing {
		if rangesOverlap(candidate, prev) {
			return true
		}
	}
	return false
}

func rangesOverlap(a, b GoCloneBlock) bool {
	return a.Line <= blockEnd(b) && b.Line <= blockEnd(a)
}

func blockEnd(b GoCloneBlock) int {
	if b.EndLine < b.Line {
		return b.Line
	}
	return b.EndLine
}
