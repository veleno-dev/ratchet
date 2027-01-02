package lang

import (
	"fmt"
	"strings"

	"github.com/odvcencio/gotreesitter"
	"github.com/veleno-dev/ratchet/internal/model"
)

func buildFuncMetric(ctx *TreeContext, fn TreeFunc) model.FuncMetric {
	loc := fn.EndLine - fn.Line + 1
	if loc < 1 {
		loc = 1
	}
	name := fn.Name
	if fn.QualName != "" {
		name = fn.QualName
	}
	return model.FuncMetric{
		Key:       fmt.Sprintf("%s:%s", ctx.File.Path, name),
		File:      ctx.File.Path,
		Line:      fn.Line,
		Name:      name,
		LOC:       loc,
		Params:    fn.Params,
		Cognitive: computeTreeCognitive(ctx, fn.Body),
	}
}

func computeTreeCognitive(ctx *TreeContext, body *gotreesitter.Node) int {
	if body == nil {
		return 0
	}
	return walkCognitive(ctx, body, 0, "")
}

func walkCognitive(ctx *TreeContext, n *gotreesitter.Node, depth int, parentBoolOp string) int {
	if n == nil {
		return 0
	}
	typ := ctx.Type(n)
	if ctx.Spec.CommentTypes[typ] || ctx.Spec.StringTypes[typ] {
		return 0
	}
	if ctx.Spec.ElseClauseType != "" && typ == ctx.Spec.ElseClauseType {
		return walkElseClause(ctx, n, depth)
	}
	if ctx.Spec.BoolOpType != "" && typ == ctx.Spec.BoolOpType {
		return walkBoolExpr(ctx, n, depth, parentBoolOp)
	}
	score := 0
	nextDepth := depth
	if ctx.Spec.FlatBranchTypes[typ] {
		score++
		nextDepth = depth + 1
	} else if ctx.Spec.BranchTypes[typ] {
		score += 1 + depth
		nextDepth = depth + 1
	}
	for i := 0; i < n.ChildCount(); i++ {
		child := n.Child(i)
		childDepth := nextDepth
		if ctx.Spec.FlatBranchTypes[ctx.Type(child)] || (ctx.Spec.ElseClauseType != "" && ctx.Type(child) == ctx.Spec.ElseClauseType) {
			childDepth = depth
		}
		score += walkCognitive(ctx, child, childDepth, "")
	}
	return score
}

func walkElseClause(ctx *TreeContext, n *gotreesitter.Node, depth int) int {
	score := 1
	if ctx.Spec.IfStmtType != "" {
		for i := 0; i < n.NamedChildCount(); i++ {
			child := n.NamedChild(i)
			if ctx.Type(child) == ctx.Spec.IfStmtType {
				return score + walkFlatIf(ctx, child, depth)
			}
		}
	}
	for i := 0; i < n.ChildCount(); i++ {
		score += walkCognitive(ctx, n.Child(i), depth+1, "")
	}
	return score
}

func walkFlatIf(ctx *TreeContext, n *gotreesitter.Node, depth int) int {
	score := 0
	for i := 0; i < n.ChildCount(); i++ {
		child := n.Child(i)
		if ctx.Type(child) == ctx.Spec.ElseClauseType {
			score += walkElseClause(ctx, child, depth)
			continue
		}
		score += walkCognitive(ctx, child, depth+1, "")
	}
	return score
}

func walkBoolExpr(ctx *TreeContext, n *gotreesitter.Node, depth int, parentBoolOp string) int {
	op := boolOpToken(ctx, n)
	if op == "" {
		score := 0
		for i := 0; i < n.ChildCount(); i++ {
			score += walkCognitive(ctx, n.Child(i), depth, "")
		}
		return score
	}
	score := 0
	if op != parentBoolOp {
		score = 1
	}
	for i := 0; i < n.ChildCount(); i++ {
		score += walkCognitive(ctx, n.Child(i), depth, op)
	}
	return score
}

func boolOpToken(ctx *TreeContext, n *gotreesitter.Node) string {
	if opNode := ctx.Field(n, "operator"); opNode != nil {
		if tok := strings.TrimSpace(ctx.Text(opNode)); ctx.Spec.BoolOpTokens[tok] {
			return tok
		}
		return ""
	}
	for i := 0; i < n.ChildCount(); i++ {
		child := n.Child(i)
		if !child.IsNamed() {
			if tok := strings.TrimSpace(ctx.Text(child)); ctx.Spec.BoolOpTokens[tok] {
				return tok
			}
		}
	}
	return ""
}

func emitTreeClones(ctx *TreeContext, funcs []TreeFunc) []cloneBlock {
	var out []cloneBlock
	for _, fn := range funcs {
		if fn.Body == nil || fn.Body.NamedChildCount() == 0 {
			continue
		}
		spans := collectBodyStmtSpans(ctx, fn.Body)
		appendCloneSpans(ctx.File.Path, ctx.StartLine(fn.Body), ctx.EndLine(fn.Body), spans, &out)
	}
	return out
}

func collectBodyStmtSpans(ctx *TreeContext, body *gotreesitter.Node) []stmtTokenSpan {
	spans := make([]stmtTokenSpan, 0, body.NamedChildCount())
	for i := 0; i < body.NamedChildCount(); i++ {
		stmt := body.NamedChild(i)
		if ctx.Spec.CommentTypes[ctx.Type(stmt)] {
			continue
		}
		tokens := normalizeSubtreeTokens(ctx, stmt)
		if len(tokens) == 0 {
			continue
		}
		spans = append(spans, stmtTokenSpan{
			line:    ctx.StartLine(stmt),
			endLine: ctx.EndLine(stmt),
			tokens:  tokens,
		})
	}
	return spans
}

func normalizeSubtreeTokens(ctx *TreeContext, root *gotreesitter.Node) []string {
	var tokens []string
	gotreesitter.Walk(root, func(n *gotreesitter.Node, _ int) gotreesitter.WalkAction {
		typ := ctx.Type(n)
		if ctx.Spec.CommentTypes[typ] {
			return gotreesitter.WalkSkipChildren
		}
		if ctx.Spec.StringTypes[typ] {
			tokens = append(tokens, "STR")
			return gotreesitter.WalkSkipChildren
		}
		if ctx.Spec.NumberTypes[typ] {
			tokens = append(tokens, "NUM")
			return gotreesitter.WalkSkipChildren
		}
		if n.ChildCount() > 0 {
			return gotreesitter.WalkContinue
		}
		if ctx.Spec.IdentTypes[typ] {
			text := ctx.Text(n)
			if ctx.Spec.KeywordTokens[text] {
				tokens = append(tokens, text)
			} else {
				tokens = append(tokens, "ID")
			}
			return gotreesitter.WalkSkipChildren
		}
		if text := strings.TrimSpace(ctx.Text(n)); text != "" {
			tokens = append(tokens, text)
		}
		return gotreesitter.WalkSkipChildren
	})
	return tokens
}

func scanTreeUniversalQuality(ctx *TreeContext) []model.QualityFinding {
	var out []model.QualityFinding
	out = append(out, ScanSuppressMarkers(ctx.File.Path, ctx.Spec.Lang, ctx.File.Data)...)
	if len(ctx.Spec.StmtContainerTypes) > 0 {
		out = append(out, scanTreeSemicolonPack(ctx)...)
	}
	if ctx.Spec.TernaryType != "" {
		out = append(out, scanTreeNestedTernary(ctx)...)
	}
	return out
}

func scanTreeSemicolonPack(ctx *TreeContext) []model.QualityFinding {
	var out []model.QualityFinding
	flagged := map[int]bool{}
	suffix := ctx.Spec.SemicolonKeySuffix
	if suffix == "" {
		suffix = "semicolon"
	}
	gotreesitter.Walk(ctx.Tree.RootNode(), func(n *gotreesitter.Node, _ int) gotreesitter.WalkAction {
		if !ctx.Spec.StmtContainerTypes[ctx.Type(n)] {
			return gotreesitter.WalkContinue
		}
		checkContainerSameLineStmts(ctx, n, suffix, flagged, &out)
		return gotreesitter.WalkContinue
	})
	return out
}

func checkContainerSameLineStmts(ctx *TreeContext, container *gotreesitter.Node, suffix string, flagged map[int]bool, out *[]model.QualityFinding) {
	prevLine := -1
	sawSemi := false
	for i := 0; i < container.ChildCount(); i++ {
		child := container.Child(i)
		if !child.IsNamed() {
			if ctx.Text(child) == ";" {
				sawSemi = true
			}
			continue
		}
		if ctx.Spec.CommentTypes[ctx.Type(child)] {
			continue
		}
		line := ctx.StartLine(child)
		if prevLine == line && (sawSemi || endsWithSemicolon(ctx, container, i-1)) && !flagged[line] {
			flagged[line] = true
			*out = append(*out, ctx.Finding(
				"code-golf",
				suffix,
				line,
				fmt.Sprintf("%s:%d: multiple semicolon-packed statements on one line", ctx.File.Path, line),
				"Put each statement on its own line.",
			))
		}
		prevLine = ctx.EndLine(child)
		sawSemi = false
	}
}

func endsWithSemicolon(ctx *TreeContext, container *gotreesitter.Node, idx int) bool {
	for i := idx; i >= 0; i-- {
		ch := container.Child(i)
		if ch.IsNamed() && !ctx.Spec.CommentTypes[ctx.Type(ch)] {
			return strings.HasSuffix(strings.TrimSpace(ctx.Text(ch)), ";")
		}
	}
	return false
}

func scanTreeNestedTernary(ctx *TreeContext) []model.QualityFinding {
	var out []model.QualityFinding
	flagged := map[int]bool{}
	suffix := ctx.Spec.TernaryKeySuffix
	if suffix == "" {
		suffix = "nested-ternary"
	}
	gotreesitter.Walk(ctx.Tree.RootNode(), func(n *gotreesitter.Node, _ int) gotreesitter.WalkAction {
		if ctx.Type(n) != ctx.Spec.TernaryType {
			return gotreesitter.WalkContinue
		}
		if !hasAncestorType(ctx, n.Parent(), ctx.Spec.TernaryType) {
			return gotreesitter.WalkContinue
		}
		line := ctx.StartLine(n)
		if flagged[line] {
			return gotreesitter.WalkContinue
		}
		flagged[line] = true
		out = append(out, ctx.Finding(
			"code-golf",
			suffix,
			line,
			fmt.Sprintf("%s:%d: chained nested ternary expression", ctx.File.Path, line),
			"Replace the nested ternary with an if/else statement or named helper.",
		))
		return gotreesitter.WalkContinue
	})
	return out
}

func hasAncestorType(ctx *TreeContext, n *gotreesitter.Node, target string) bool {
	for cur := n; cur != nil; cur = cur.Parent() {
		if ctx.Type(cur) == target {
			return true
		}
	}
	return false
}
