package lang

import (
	"fmt"
	"strings"

	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
)

func isTSXFile(filePath string) bool {
	return strings.HasSuffix(filePath, ".tsx") || strings.HasSuffix(filePath, ".jsx")
}

func inspectTSXQuality(filePath string, toks []tsTok, funcs []tsFunc, quality config.Quality) []model.QualityFinding {
	var components []tsFunc
	var nonComponents []tsFunc
	for _, fn := range funcs {
		if isTSXComponent(toks, fn) {
			components = append(components, fn)
		} else {
			nonComponents = append(nonComponents, fn)
		}
	}
	if len(components) == 0 {
		return nil
	}
	var out []model.QualityFinding
	if quality.MaxComponentsPerFile > 0 && len(components) > quality.MaxComponentsPerFile {
		out = append(out, model.QualityFinding{
			Rule:    "tsx-components-per-file",
			Key:     filePath + ":components",
			Target:  filePath,
			File:    filePath,
			Line:    components[quality.MaxComponentsPerFile].line,
			Message: fmt.Sprintf("%s declares %d JSX components (max %d)", filePath, len(components), quality.MaxComponentsPerFile),
			Fix:     "Keep one JSX component per file and move extra components to their own files.",
		})
	}
	for _, comp := range components {
		loc := comp.endLine - comp.line + 1
		if quality.MaxComponentLOC > 0 && loc > quality.MaxComponentLOC {
			key := filePath + ":" + comp.name
			out = append(out, model.QualityFinding{
				Rule:    "tsx-component-loc",
				Key:     key,
				Target:  key,
				File:    filePath,
				Line:    comp.line,
				Message: fmt.Sprintf("component %s is %d LOC (max %d)", comp.name, loc, quality.MaxComponentLOC),
				Fix:     "Split sub-views or state logic out of the component into child components or hooks.",
			})
		}
		out = append(out, inspectTSXHooks(filePath, toks, comp, quality)...)
	}
	out = append(out, checkTSXMixedLogic(filePath, nonComponents, quality.MaxMixedLogicLOC)...)
	return out
}

func checkTSXMixedLogic(filePath string, nonComponents []tsFunc, maxLOC int) []model.QualityFinding {
	if maxLOC <= 0 {
		return nil
	}
	var out []model.QualityFinding
	for _, fn := range nonComponents {
		if !fn.isTopLevel {
			continue
		}
		loc := fn.endLine - fn.line + 1
		if loc < maxLOC {
			continue
		}
		key := filePath + ":" + fn.name
		out = append(out, model.QualityFinding{
			Rule:    "tsx-mixed-logic",
			Key:     key,
			Target:  key,
			File:    filePath,
			Line:    fn.line,
			Message: fmt.Sprintf("non-component function %s (%d LOC) mixed into JSX component file", fn.name, loc),
			Fix:     "Extract pure logic helpers into a dedicated .ts module.",
		})
	}
	return out
}

func isTSXComponent(toks []tsTok, fn tsFunc) bool {
	if !isPascalCase(fn.name) {
		return false
	}
	end := min(fn.bodyEnd+1, len(toks))
	for i := fn.bodyStart; i < end; i++ {
		if isJSXStart(toks, i) {
			return true
		}
	}
	return false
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

func isJSXStart(toks []tsTok, idx int) bool {
	if toks[idx].val != "<" || idx+1 >= len(toks) {
		return false
	}
	if idx > 0 {
		prev := toks[idx-1]
		switch prev.val {
		case "return", "=>", "(", "?", ":", ",", "{", "&&", "||", "??":
		default:
			return false
		}
	}
	next := toks[idx+1]
	return next.val == ">" || next.val == "/" || next.kind == tsWord
}

var tsxStateHooks = map[string]bool{
	"useState":     true,
	"createSignal": true,
	"useReducer":   true,
}

var tsxEffectHooks = map[string]bool{
	"useEffect":    true,
	"createEffect": true,
}

func inspectTSXHooks(filePath string, toks []tsTok, comp tsFunc, quality config.Quality) []model.QualityFinding {
	stateCount := 0
	effectCount := 0
	end := min(comp.bodyEnd+1, len(toks))
	for i := comp.bodyStart; i < end; i++ {
		tok := toks[i]
		if tok.kind != tsWord {
			continue
		}
		if !isHookCall(toks, i) {
			continue
		}
		if tsxStateHooks[tok.val] {
			stateCount++
		} else if tsxEffectHooks[tok.val] {
			effectCount++
		}
	}
	var out []model.QualityFinding
	if quality.MaxStateHooks > 0 && stateCount > quality.MaxStateHooks {
		key := filePath + ":" + comp.name + ":state-hooks"
		out = append(out, model.QualityFinding{
			Rule:    "tsx-hook-sprawl",
			Key:     key,
			Target:  key,
			File:    filePath,
			Line:    comp.line,
			Message: fmt.Sprintf("component %s uses %d state hooks (max %d)", comp.name, stateCount, quality.MaxStateHooks),
			Fix:     "Consolidate related state into a reducer or custom hook.",
		})
	}
	if quality.MaxEffectHooks > 0 && effectCount > quality.MaxEffectHooks {
		key := filePath + ":" + comp.name + ":effect-hooks"
		out = append(out, model.QualityFinding{
			Rule:    "tsx-hook-sprawl",
			Key:     key,
			Target:  key,
			File:    filePath,
			Line:    comp.line,
			Message: fmt.Sprintf("component %s uses %d effect hooks (max %d)", comp.name, effectCount, quality.MaxEffectHooks),
			Fix:     "Combine or extract side effects into dedicated custom hooks.",
		})
	}
	return out
}

func isHookCall(toks []tsTok, idx int) bool {
	next := idx + 1
	if next >= len(toks) {
		return false
	}
	if toks[next].val == "<" {
		next = skipBalanced(toks, next, "<", ">")
	}
	return next < len(toks) && toks[next].val == "("
}
