package lang

import (
	"strings"

	"github.com/veleno-dev/ratchet/internal/model"
)

type pyStmt struct {
	line   int
	indent int
	text   string
}

type pyFunc struct {
	name         string
	className    string
	parentIdx    int
	headerIndent int
	headerEnd    int
	startLine    int
	endLine      int
	params       int
	hasVarArgs   bool
	hasKwArgs    bool
	isDecorator  bool
	stmts        []pyStmt
	nestedCount  int
}

func (f pyFunc) qualName() string {
	if f.className != "" {
		return f.className + "." + f.name
	}
	return f.name
}

type pyModule struct {
	filePath string
	stmts    []pyStmt
	funcs    []pyFunc
	lines    []string
}

type pyBlockFrame struct {
	name    string
	funcIdx int
	indent  int
}

func parsePyModule(filePath string, lines []string) pyModule {
	mod := pyModule{filePath: filePath, lines: lines}
	var classStack []pyBlockFrame
	var defStack []pyBlockFrame

	for idx := 0; idx < len(lines); idx++ {
		lineNo := idx + 1
		trimmed := strings.TrimSpace(lines[idx])
		if trimmed == "" {
			continue
		}
		indent := countIndent(lines[idx])
		stmt := pyStmt{line: lineNo, indent: indent, text: trimmed}
		mod.stmts = append(mod.stmts, stmt)

		defStack = popFramesToIndent(defStack, indent)
		classStack = popFramesToIndent(classStack, indent)
		extendOpenFuncs(mod.funcs, defStack, lineNo)

		if frame, ok := pyClassFrame(trimmed, indent); ok {
			classStack = append(classStack, frame)
			continue
		}
		if isPyDefStart(trimmed) {
			nextIdx, newFrame, opened := appendPyDef(&mod, lines, idx, classStack, defStack)
			if opened {
				defStack = append(defStack, newFrame)
			}
			idx = nextIdx
			continue
		}
		appendPyFuncStmt(&mod, defStack, stmt)
	}

	markDecoratorFuncs(mod.funcs)
	return mod
}

func pyClassFrame(trimmed string, indent int) (pyBlockFrame, bool) {
	if !strings.HasPrefix(trimmed, "class ") || !isClassHeader(trimmed) {
		return pyBlockFrame{}, false
	}
	name := extractIdentAfter(trimmed, "class ")
	if name == "" {
		return pyBlockFrame{}, false
	}
	return pyBlockFrame{name: name, indent: indent}, true
}

func appendPyDef(mod *pyModule, lines []string, idx int, classStack, defStack []pyBlockFrame) (int, pyBlockFrame, bool) {
	indent := countIndent(lines[idx])
	fn, nextIdx, inlineBody := parsePyDefHeader(lines, idx, indent)
	setPyDefParent(mod, &fn, classStack, defStack)
	funcIdx := len(mod.funcs)
	mod.funcs = append(mod.funcs, fn)
	if inlineBody != "" {
		mod.funcs[funcIdx].stmts = append(mod.funcs[funcIdx].stmts, pyStmt{
			line:   idx + 1,
			indent: indent + 4,
			text:   inlineBody,
		})
		return nextIdx, pyBlockFrame{}, false
	}
	return nextIdx, pyBlockFrame{name: fn.name, funcIdx: funcIdx, indent: indent}, true
}

func appendPyFuncStmt(mod *pyModule, defStack []pyBlockFrame, stmt pyStmt) {
	if len(defStack) == 0 {
		return
	}
	topIdx := defStack[len(defStack)-1].funcIdx
	mod.funcs[topIdx].stmts = append(mod.funcs[topIdx].stmts, stmt)
	if isDecoratorBodyHint(stmt.text) {
		mod.funcs[topIdx].isDecorator = true
	}
}

func isClassHeader(trimmed string) bool {
	return strings.Contains(trimmed, ":") || strings.Contains(trimmed, "(")
}

func isPyDefStart(trimmed string) bool {
	return strings.HasPrefix(trimmed, "def ") || strings.HasPrefix(trimmed, "async def ")
}

func popFramesToIndent(stack []pyBlockFrame, indent int) []pyBlockFrame {
	for len(stack) > 0 && indent <= stack[len(stack)-1].indent {
		stack = stack[:len(stack)-1]
	}
	return stack
}

func extendOpenFuncs(funcs []pyFunc, defStack []pyBlockFrame, lineNo int) {
	for _, frame := range defStack {
		funcs[frame.funcIdx].endLine = lineNo
	}
}

func setPyDefParent(mod *pyModule, fn *pyFunc, classStack, defStack []pyBlockFrame) {
	if len(defStack) > 0 {
		parentIdx := defStack[len(defStack)-1].funcIdx
		fn.parentIdx = parentIdx
		mod.funcs[parentIdx].nestedCount++
		return
	}
	if len(classStack) > 0 {
		fn.className = classStack[len(classStack)-1].name
	}
}

func parsePyDefHeader(lines []string, startIdx, indent int) (pyFunc, int, string) {
	trimmed := strings.TrimSpace(lines[startIdx])
	prefix := "def "
	if strings.HasPrefix(trimmed, "async def ") {
		prefix = "async def "
	}
	name := extractIdentAfter(trimmed, prefix)
	header, endIdx := collectPyDefSignature(lines, startIdx)
	paramsStr, inlineBody := splitPyDefSignature(header)
	params, hasVarArgs, hasKwArgs := countPyParams(paramsStr)
	fn := pyFunc{
		name:         name,
		parentIdx:    -1,
		headerIndent: indent,
		headerEnd:    endIdx + 1,
		startLine:    startIdx + 1,
		endLine:      endIdx + 1,
		params:       params,
		hasVarArgs:   hasVarArgs,
		hasKwArgs:    hasKwArgs,
		isDecorator:  isDecoratorName(name),
	}
	return fn, endIdx, inlineBody
}

func collectPyDefSignature(lines []string, startIdx int) (string, int) {
	var builder strings.Builder
	depth := 0
	for i := startIdx; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if i > startIdx {
			builder.WriteByte(' ')
		}
		builder.WriteString(trimmed)
		depth += parenDelta(trimmed)
		if depth <= 0 && strings.Contains(trimmed, ":") {
			return builder.String(), i
		}
	}
	return builder.String(), startIdx
}

func parenDelta(text string) int {
	delta := 0
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '(':
			delta++
		case ')':
			delta--
		}
	}
	return delta
}

func splitPyDefSignature(header string) (params, inlineBody string) {
	openIdx := strings.IndexByte(header, '(')
	if openIdx < 0 {
		return "", ""
	}
	depth := 0
	closeIdx := -1
	for i := openIdx; i < len(header); i++ {
		if header[i] == '(' {
			depth++
		} else if header[i] == ')' {
			depth--
			if depth == 0 {
				closeIdx = i
				break
			}
		}
	}
	if closeIdx < 0 {
		return "", ""
	}
	params = header[openIdx+1 : closeIdx]
	after := header[closeIdx+1:]
	if colonIdx := strings.IndexByte(after, ':'); colonIdx >= 0 {
		inlineBody = strings.TrimSpace(after[colonIdx+1:])
	}
	return params, inlineBody
}

func countPyParams(params string) (count int, hasVarArgs, hasKwArgs bool) {
	parts := splitTopLevelCommas(params)
	for _, raw := range parts {
		part := strings.TrimSpace(raw)
		if part == "" || part == "/" || part == "*" {
			continue
		}
		if strings.HasPrefix(part, "**") {
			if !strings.Contains(part, ":") {
				hasKwArgs = true
			}
			count++
			continue
		}
		if strings.HasPrefix(part, "*") {
			if !strings.Contains(part, ":") {
				hasVarArgs = true
			}
			count++
			continue
		}
		name := leadingIdent(part)
		if name == "self" || name == "cls" {
			continue
		}
		count++
	}
	return count, hasVarArgs, hasKwArgs
}

func splitTopLevelCommas(text string) []string {
	var parts []string
	depth := 0
	start := 0
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, text[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, text[start:])
	return parts
}

func (m pyModule) funcMetrics() []model.FuncMetric {
	out := make([]model.FuncMetric, 0, len(m.funcs))
	for _, fn := range m.funcs {
		qual := fn.qualName()
		out = append(out, model.FuncMetric{
			Key:       m.filePath + ":" + qual,
			File:      m.filePath,
			Line:      fn.startLine,
			Name:      qual,
			LOC:       fn.endLine - fn.startLine + 1,
			Params:    fn.params,
			Cognitive: pyCognitive(fn.stmts),
		})
	}
	return out
}

func pyCognitive(stmts []pyStmt) int {
	score := 0
	var nestStack []int
	for _, stmt := range stmts {
		for len(nestStack) > 0 && stmt.indent <= nestStack[len(nestStack)-1] {
			nestStack = nestStack[:len(nestStack)-1]
		}
		depth := len(nestStack)
		kind := pyControlKind(stmt.text)
		if kind == "branch" {
			score += 1 + depth
			nestStack = append(nestStack, stmt.indent)
		} else if kind == "cont" {
			score++
			nestStack = append(nestStack, stmt.indent)
		}
		if hasInlineTernary(stmt.text) {
			score += 1 + depth
		}
		score += countBoolOps(stmt.text)
	}
	return score
}

func pyControlKind(text string) string {
	switch {
	case strings.HasPrefix(text, "if "),
		strings.HasPrefix(text, "for "),
		strings.HasPrefix(text, "async for "),
		strings.HasPrefix(text, "while "),
		strings.HasPrefix(text, "with "),
		strings.HasPrefix(text, "async with "),
		isPyExceptLine(text):
		return "branch"
	case strings.HasPrefix(text, "elif "),
		strings.HasPrefix(text, "else:"):
		return "cont"
	default:
		return ""
	}
}

func hasInlineTernary(text string) bool {
	if strings.HasPrefix(text, "if ") || strings.HasPrefix(text, "elif ") {
		return false
	}
	ifCount, elseCount := countTernaryKeywords(text)
	return ifCount > 0 && elseCount > 0
}

func (m pyModule) cloneBlocks() []cloneBlock {
	var out []cloneBlock
	for _, fn := range m.funcs {
		if len(fn.stmts) == 0 {
			continue
		}
		spans := make([]stmtTokenSpan, len(fn.stmts))
		for i, stmt := range fn.stmts {
			spans[i] = stmtTokenSpan{line: stmt.line, endLine: stmt.line, tokens: tokenizePyStmt(stmt.text)}
		}
		appendCloneSpans(m.filePath, fn.stmts[0].line, fn.stmts[len(fn.stmts)-1].line, spans, &out)
	}
	return out
}
