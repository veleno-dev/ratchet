package lang

import (
	"fmt"
	"strings"

	"github.com/odvcencio/gotreesitter"
	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
)

const pyNestedDefMinLOC = 8

func inspectPyQuality(ctx *TreeContext, funcs []TreeFunc, cfg config.Config) []model.QualityFinding {
	var out []model.QualityFinding
	out = append(out, checkPyFuncRules(ctx, funcs)...)
	out = append(out, checkPyASTPatterns(ctx, funcs)...)
	out = append(out, checkPyTopLevelSprawl(ctx, cfg.Quality.MaxPyTopLevel)...)
	return out
}

func checkPyFuncRules(ctx *TreeContext, funcs []TreeFunc) []model.QualityFinding {
	var out []model.QualityFinding
	for _, fn := range funcs {
		loc := fn.EndLine - fn.Line + 1
		if fn.ParentName != "" && loc >= pyNestedDefMinLOC {
			out = append(out, ctx.Finding(
				"py-nested-def", fn.QualName, fn.Line,
				fmt.Sprintf("%s:%d: nested def %s spans %d LOC", ctx.File.Path, fn.Line, fn.Name, loc),
				"Extract the nested function to module level or a class method.",
			))
		}
		if fn.NestedCount > 1 {
			out = append(out, ctx.Finding(
				"py-nested-def", fn.QualName+":multi", fn.Line,
				fmt.Sprintf("%s:%d: function %s declares %d nested defs", ctx.File.Path, fn.Line, fn.Name, fn.NestedCount),
				"Extract nested helper functions to module level.",
			))
		}
		if fn.HasVarArgs && fn.HasKwArgs && !fn.IsDecorator {
			out = append(out, ctx.Finding(
				"py-kwargs-soup", fn.QualName+":passthrough", fn.Line,
				fmt.Sprintf("%s:%d: function %s accepts untyped *args and **kwargs passthrough", ctx.File.Path, fn.Line, fn.Name),
				"Replace *args/**kwargs with explicit parameters or a typed dataclass.",
			))
		}
		out = append(out, checkPyInlineImports(ctx, fn)...)
	}
	return out
}

func checkPyInlineImports(ctx *TreeContext, fn TreeFunc) []model.QualityFinding {
	if fn.Body == nil {
		return nil
	}
	var out []model.QualityFinding
	gotreesitter.Walk(fn.Body, func(n *gotreesitter.Node, _ int) gotreesitter.WalkAction {
		typ := ctx.Type(n)
		if typ == "function_definition" {
			return gotreesitter.WalkSkipChildren
		}
		if typ == "import_statement" || typ == "import_from_statement" {
			line := ctx.StartLine(n)
			out = append(out, ctx.Finding(
				"py-inline-import", fn.QualName+":inline-import", line,
				fmt.Sprintf("%s:%d: inline import inside %s", ctx.File.Path, line, fn.Name),
				"Move imports to the top of the module.",
			))
			return gotreesitter.WalkSkipChildren
		}
		return gotreesitter.WalkContinue
	})
	return out
}

func checkPyASTPatterns(ctx *TreeContext, funcs []TreeFunc) []model.QualityFinding {
	var out []model.QualityFinding
	gotreesitter.Walk(ctx.Tree.RootNode(), func(n *gotreesitter.Node, _ int) gotreesitter.WalkAction {
		switch ctx.Type(n) {
		case "except_clause":
			out = append(out, checkPyExceptClause(ctx, n)...)
		case "assignment":
			if isPyPrivateAttrAssign(ctx, n) {
				line := ctx.StartLine(n)
				out = append(out, ctx.Finding(
					"py-monkey-patch", "monkey", line,
					fmt.Sprintf("%s:%d: runtime monkey-patch of private attribute or MethodType", ctx.File.Path, line),
					"Use a public method or subclass instead of patching private attributes at runtime.",
				))
			}
		case "call":
			if fn := ctx.Field(n, "function"); fn != nil && (ctx.Text(fn) == "MethodType" || strings.HasSuffix(ctx.Text(fn), ".MethodType")) {
				line := ctx.StartLine(n)
				out = append(out, ctx.Finding(
					"py-monkey-patch", "monkey", line,
					fmt.Sprintf("%s:%d: runtime monkey-patch of private attribute or MethodType", ctx.File.Path, line),
					"Use a public method or subclass instead of patching private attributes at runtime.",
				))
			}
		case "dictionary_splat":
			line := ctx.StartLine(n)
			if !inPyDecoratorRange(funcs, line) && strings.Contains(strings.ToLower(ctx.Text(n)), "kwargs") {
				out = append(out, ctx.Finding(
					"py-kwargs-soup", "unpack", line,
					fmt.Sprintf("%s:%d: **kwargs dictionary unpacking", ctx.File.Path, line),
					"Pass explicit named arguments instead of unpacking a kwargs dict.",
				))
			}
		}
		return gotreesitter.WalkContinue
	})
	return out
}

func inPyDecoratorRange(funcs []TreeFunc, line int) bool {
	for _, fn := range funcs {
		if fn.IsDecorator && line >= fn.Line && line <= fn.EndLine {
			return true
		}
	}
	return false
}

func isPyPrivateAttrAssign(ctx *TreeContext, n *gotreesitter.Node) bool {
	left := ctx.Field(n, "left")
	if left == nil || ctx.Type(left) != "attribute" {
		return false
	}
	obj := ctx.Text(ctx.Field(left, "object"))
	attr := ctx.Text(ctx.Field(left, "attribute"))
	return obj != "" && obj != "self" && obj != "cls" && strings.HasPrefix(attr, "_") && !strings.HasPrefix(attr, "__")
}

func checkPyExceptClause(ctx *TreeContext, n *gotreesitter.Node) []model.QualityFinding {
	var out []model.QualityFinding
	body := findPyChildType(ctx, n, "block")
	line := ctx.StartLine(n)
	if isPySilentExceptBody(ctx, body) {
		out = append(out, ctx.Finding(
			"silent-catch", "except", line,
			fmt.Sprintf("%s:%d: except handler silently discards error", ctx.File.Path, line),
			"Handle, log, or re-raise the exception instead of ignoring it.",
		))
	}
	if isPyBroadExceptHeader(ctx, n, body) && !pyBlockRaises(ctx, body) {
		out = append(out, ctx.Finding(
			"py-broad-except", "broad", line,
			fmt.Sprintf("%s:%d: broad except handler without raise", ctx.File.Path, line),
			"Catch a specific exception type or re-raise after handling.",
		))
	}
	return out
}

func findPyChildType(ctx *TreeContext, n *gotreesitter.Node, target string) *gotreesitter.Node {
	for i := 0; i < n.NamedChildCount(); i++ {
		if ch := n.NamedChild(i); ctx.Type(ch) == target {
			return ch
		}
	}
	return nil
}

func isPySilentExceptBody(ctx *TreeContext, body *gotreesitter.Node) bool {
	if body == nil {
		return false
	}
	var stmts []*gotreesitter.Node
	for i := 0; i < body.NamedChildCount(); i++ {
		ch := body.NamedChild(i)
		if !ctx.Spec.CommentTypes[ctx.Type(ch)] {
			stmts = append(stmts, ch)
		}
	}
	if len(stmts) != 1 {
		return false
	}
	typ := ctx.Type(stmts[0])
	if typ == "pass_statement" || typ == "continue_statement" || typ == "ellipsis" {
		return true
	}
	return strings.TrimSpace(ctx.Text(stmts[0])) == "..."
}

func isPyBroadExceptHeader(ctx *TreeContext, clause, body *gotreesitter.Node) bool {
	hasType := false
	broad := false
	for i := 0; i < clause.NamedChildCount(); i++ {
		ch := clause.NamedChild(i)
		if ch == body || ctx.Spec.CommentTypes[ctx.Type(ch)] {
			continue
		}
		hasType = true
		gotreesitter.Walk(ch, func(sub *gotreesitter.Node, _ int) gotreesitter.WalkAction {
			if ctx.Type(sub) == "identifier" {
				if name := ctx.Text(sub); name == "Exception" || name == "BaseException" {
					broad = true
					return gotreesitter.WalkStop
				}
			}
			return gotreesitter.WalkContinue
		})
	}
	return !hasType || broad
}

func pyBlockRaises(ctx *TreeContext, body *gotreesitter.Node) bool {
	if body == nil {
		return false
	}
	found := false
	gotreesitter.Walk(body, func(n *gotreesitter.Node, _ int) gotreesitter.WalkAction {
		if ctx.Type(n) == "raise_statement" {
			found = true
			return gotreesitter.WalkStop
		}
		return gotreesitter.WalkContinue
	})
	return found
}

func checkPyTopLevelSprawl(ctx *TreeContext, maxTopLevel int) []model.QualityFinding {
	if maxTopLevel <= 0 {
		return nil
	}
	root := ctx.Tree.RootNode()
	count := 0
	for i := 0; i < root.NamedChildCount(); i++ {
		ch := root.NamedChild(i)
		switch ctx.Type(ch) {
		case "comment", "function_definition", "class_definition", "decorated_definition",
			"import_statement", "import_from_statement":
			continue
		case "if_statement":
			if cond := ctx.Field(ch, "condition"); cond != nil && strings.Contains(ctx.Text(cond), "__name__") {
				continue
			}
		}
		count++
	}
	if count <= maxTopLevel {
		return nil
	}
	return []model.QualityFinding{
		ctx.Finding(
			"py-top-level-sprawl", "top-level", 1,
			fmt.Sprintf("%s: %d executable top-level statements (max %d)", ctx.File.Path, count, maxTopLevel),
			"Move executable script logic into main() under if __name__ == '__main__':.",
		),
	}
}
