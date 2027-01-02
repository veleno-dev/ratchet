package lang

import (
	"fmt"
	"strings"

	"github.com/odvcencio/gotreesitter"
	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
)

var (
	tsxStateHooks  = map[string]bool{"useState": true, "createSignal": true, "useReducer": true}
	tsxEffectHooks = map[string]bool{"useEffect": true, "createEffect": true}
)

func inspectTSQuality(ctx *TreeContext, funcs []TreeFunc, cfg config.Config) []model.QualityFinding {
	q := cfg.Quality
	var out []model.QualityFinding
	out = append(out, scanTSSilentCatch(ctx)...)
	out = append(out, scanTSCallbackDepth(ctx, q.MaxCallbackDepth)...)
	out = append(out, scanTSAnyLeak(ctx)...)
	if finding, ok := scanTSExportSprawl(ctx, q.MaxTSExports); ok {
		out = append(out, finding)
	}
	if isTSXFile(ctx.File.Path) {
		out = append(out, inspectTSXQuality(ctx, funcs, q)...)
	}
	return out
}

func isTSXFile(filePath string) bool {
	lower := strings.ToLower(filePath)
	return strings.HasSuffix(lower, ".tsx") || strings.HasSuffix(lower, ".jsx")
}

func scanTSSilentCatch(ctx *TreeContext) []model.QualityFinding {
	var out []model.QualityFinding
	gotreesitter.Walk(ctx.Tree.RootNode(), func(n *gotreesitter.Node, _ int) gotreesitter.WalkAction {
		if ctx.Type(n) != "catch_clause" {
			return gotreesitter.WalkContinue
		}
		body := ctx.Field(n, "body")
		if body != nil && countNonCommentNamedChildren(ctx, body) == 0 {
			line := ctx.StartLine(n)
			out = append(out, ctx.Finding(
				"silent-catch", "silent-catch", line,
				fmt.Sprintf("%s:%d: empty catch block silently swallows error", ctx.File.Path, line),
				"Handle, log, or rethrow the caught error instead of ignoring it.",
			))
		}
		return gotreesitter.WalkContinue
	})
	return out
}

func countNonCommentNamedChildren(ctx *TreeContext, n *gotreesitter.Node) int {
	count := 0
	for i := 0; i < n.NamedChildCount(); i++ {
		if !ctx.Spec.CommentTypes[ctx.Type(n.NamedChild(i))] {
			count++
		}
	}
	return count
}

type callbackWalker struct {
	ctx      *TreeContext
	maxDepth int
	out      []model.QualityFinding
}

func scanTSCallbackDepth(ctx *TreeContext, maxDepth int) []model.QualityFinding {
	if maxDepth <= 0 {
		return nil
	}
	walker := callbackWalker{ctx: ctx, maxDepth: maxDepth}
	walker.walk(ctx.Tree.RootNode(), 0, false)
	return walker.out
}

func (w *callbackWalker) walk(n *gotreesitter.Node, depth int, flagged bool) {
	if n == nil {
		return
	}
	if isCallbackArg(w.ctx, n, w.ctx.Type(n)) {
		depth++
		if depth >= w.maxDepth && !flagged {
			flagged = true
			line := w.ctx.StartLine(n)
			w.out = append(w.out, w.ctx.Finding(
				"ts-callback-depth", "callback-depth", line,
				fmt.Sprintf("%s:%d: callback nesting depth %d >= %d", w.ctx.File.Path, line, depth, w.maxDepth),
				"Flatten nested callbacks with async/await or extracted helper functions.",
			))
		}
	}
	for i := 0; i < n.NamedChildCount(); i++ {
		w.walk(n.NamedChild(i), depth, flagged)
	}
}

func isCallbackArg(ctx *TreeContext, n *gotreesitter.Node, typ string) bool {
	if typ != "arrow_function" && typ != "function_expression" {
		return false
	}
	body := ctx.Field(n, "body")
	if body == nil || ctx.Type(body) != "statement_block" {
		return false
	}
	return n.Parent() != nil && ctx.Type(n.Parent()) == "arguments"
}

func scanTSAnyLeak(ctx *TreeContext) []model.QualityFinding {
	var out []model.QualityFinding
	gotreesitter.Walk(ctx.Tree.RootNode(), func(n *gotreesitter.Node, _ int) gotreesitter.WalkAction {
		if ctx.Type(n) != "predefined_type" || ctx.Text(n) != "any" {
			return gotreesitter.WalkContinue
		}
		kind := ""
		switch ctx.Type(n.Parent()) {
		case "type_annotation":
			kind = ": any"
		case "as_expression":
			kind = "as any"
		default:
			return gotreesitter.WalkContinue
		}
		line := ctx.StartLine(n)
		out = append(out, ctx.Finding(
			"ts-any-leak", "any-leak", line,
			fmt.Sprintf("%s:%d: explicit %q escapes type checking", ctx.File.Path, line, kind),
			"Replace any with a specific type or unknown narrowed by a type guard.",
		))
		return gotreesitter.WalkContinue
	})
	return out
}

func scanTSExportSprawl(ctx *TreeContext, maxExports int) (model.QualityFinding, bool) {
	if maxExports <= 0 {
		return model.QualityFinding{}, false
	}
	root := ctx.Tree.RootNode()
	exports := 0
	for i := 0; i < root.NamedChildCount(); i++ {
		child := root.NamedChild(i)
		if ctx.Type(child) != "export_statement" {
			continue
		}
		exports += countExportStmtSymbols(ctx, child)
	}
	if exports <= maxExports {
		return model.QualityFinding{}, false
	}
	return model.QualityFinding{
		Rule:    "ts-export-sprawl",
		Key:     ctx.File.Path + ":exports",
		Target:  ctx.File.Path,
		File:    ctx.File.Path,
		Line:    1,
		Message: fmt.Sprintf("%s exports %d symbols (max %d)", ctx.File.Path, exports, maxExports),
		Fix:     "Split the module into smaller focused modules with narrower public surfaces.",
	}, true
}

func countExportStmtSymbols(ctx *TreeContext, stmt *gotreesitter.Node) int {
	for i := 0; i < stmt.NamedChildCount(); i++ {
		child := stmt.NamedChild(i)
		if ctx.Type(child) == "export_clause" {
			count := 0
			for j := 0; j < child.NamedChildCount(); j++ {
				if ctx.Type(child.NamedChild(j)) == "export_specifier" {
					count++
				}
			}
			return count
		}
	}
	return 1
}

func inspectTSXQuality(ctx *TreeContext, funcs []TreeFunc, q config.Quality) []model.QualityFinding {
	var components []TreeFunc
	var nonComponents []TreeFunc
	for _, fn := range funcs {
		if isTSXComponent(ctx, fn) {
			components = append(components, fn)
		} else {
			nonComponents = append(nonComponents, fn)
		}
	}
	if len(components) == 0 {
		return nil
	}
	var out []model.QualityFinding
	if q.MaxComponentsPerFile > 0 && len(components) > q.MaxComponentsPerFile {
		out = append(out, model.QualityFinding{
			Rule:    "tsx-components-per-file",
			Key:     ctx.File.Path + ":components",
			Target:  ctx.File.Path,
			File:    ctx.File.Path,
			Line:    components[q.MaxComponentsPerFile].Line,
			Message: fmt.Sprintf("%s declares %d JSX components (max %d)", ctx.File.Path, len(components), q.MaxComponentsPerFile),
			Fix:     "Keep one JSX component per file and move extra components to their own files.",
		})
	}
	for _, comp := range components {
		loc := comp.EndLine - comp.Line + 1
		if q.MaxComponentLOC > 0 && loc > q.MaxComponentLOC {
			out = append(out, ctx.Finding(
				"tsx-component-loc", comp.Name, comp.Line,
				fmt.Sprintf("component %s is %d LOC (max %d)", comp.Name, loc, q.MaxComponentLOC),
				"Split sub-views or state logic out of the component into child components or hooks.",
			))
		}
		out = append(out, inspectTSXHooks(ctx, comp, q)...)
	}
	out = append(out, checkTSXMixedLogic(ctx, nonComponents, q.MaxMixedLogicLOC)...)
	return out
}

func isTSXComponent(ctx *TreeContext, fn TreeFunc) bool {
	if !isPascalCase(fn.Name) || fn.Body == nil {
		return false
	}
	hasJSX := false
	gotreesitter.Walk(fn.Body, func(n *gotreesitter.Node, _ int) gotreesitter.WalkAction {
		if hasJSX {
			return gotreesitter.WalkStop
		}
		switch ctx.Type(n) {
		case "jsx_element", "jsx_self_closing_element", "jsx_fragment":
			hasJSX = true
			return gotreesitter.WalkStop
		}
		return gotreesitter.WalkContinue
	})
	return hasJSX
}

func isPascalCase(name string) bool {
	if len(name) < 2 || name[0] < 'A' || name[0] > 'Z' {
		return false
	}
	for i := 1; i < len(name); i++ {
		if name[i] >= 'a' && name[i] <= 'z' {
			return true
		}
	}
	return false
}

func inspectTSXHooks(ctx *TreeContext, comp TreeFunc, q config.Quality) []model.QualityFinding {
	stateCount, effectCount := 0, 0
	gotreesitter.Walk(comp.Body, func(n *gotreesitter.Node, _ int) gotreesitter.WalkAction {
		if ctx.Type(n) != "call_expression" {
			return gotreesitter.WalkContinue
		}
		fnName := ctx.Text(ctx.Field(n, "function"))
		if tsxStateHooks[fnName] {
			stateCount++
		} else if tsxEffectHooks[fnName] {
			effectCount++
		}
		return gotreesitter.WalkContinue
	})
	var out []model.QualityFinding
	if q.MaxStateHooks > 0 && stateCount > q.MaxStateHooks {
		out = append(out, ctx.Finding(
			"tsx-hook-sprawl", comp.Name+":state-hooks", comp.Line,
			fmt.Sprintf("component %s uses %d state hooks (max %d)", comp.Name, stateCount, q.MaxStateHooks),
			"Consolidate related state into a reducer or custom hook.",
		))
	}
	if q.MaxEffectHooks > 0 && effectCount > q.MaxEffectHooks {
		out = append(out, ctx.Finding(
			"tsx-hook-sprawl", comp.Name+":effect-hooks", comp.Line,
			fmt.Sprintf("component %s uses %d effect hooks (max %d)", comp.Name, effectCount, q.MaxEffectHooks),
			"Combine or extract side effects into dedicated custom hooks.",
		))
	}
	return out
}

func checkTSXMixedLogic(ctx *TreeContext, nonComponents []TreeFunc, maxLOC int) []model.QualityFinding {
	if maxLOC <= 0 {
		return nil
	}
	var out []model.QualityFinding
	for _, fn := range nonComponents {
		if !fn.IsTopLevel {
			continue
		}
		loc := fn.EndLine - fn.Line + 1
		if loc < maxLOC {
			continue
		}
		out = append(out, ctx.Finding(
			"tsx-mixed-logic", fn.Name, fn.Line,
			fmt.Sprintf("non-component function %s (%d LOC) mixed into JSX component file", fn.Name, loc),
			"Extract pure logic helpers into a dedicated .ts module.",
		))
	}
	return out
}
