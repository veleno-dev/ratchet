package lang

import "github.com/veleno-dev/ratchet/internal/model"

type tsFunc struct {
	file       string
	scope      string
	name       string
	className  string
	line       int
	endLine    int
	bodyStart  int
	bodyEnd    int
	hasBrace   bool
	isTopLevel bool
	params     int
	cognitive  int
}

func (f tsFunc) toMetric() model.FuncMetric {
	key := f.file + ":" + f.name
	if f.className != "" {
		key = f.file + ":" + f.className + "." + f.name
	}
	loc := f.endLine - f.line + 1
	if loc < 1 {
		loc = 1
	}
	return model.FuncMetric{
		Key:       key,
		File:      f.file,
		Line:      f.line,
		Name:      f.name,
		LOC:       loc,
		Params:    f.params,
		Cognitive: f.cognitive,
	}
}

type tsClassFrame struct {
	name  string
	depth int
}

type tsFuncSpec struct {
	name       string
	className  string
	line       int
	bodyStart  int
	bodyEnd    int
	params     int
	hasBrace   bool
	isTopLevel bool
}

type tsFuncExtractor struct {
	filePath string
	toks     []tsTok
	classes  []tsClassFrame
	depth    int
	out      []tsFunc
}

func extractTSFuncs(filePath string, toks []tsTok) []tsFunc {
	ex := tsFuncExtractor{filePath: filePath, toks: toks}
	for i, tok := range toks {
		ex.step(i, tok)
	}
	return ex.out
}

func (e *tsFuncExtractor) step(idx int, tok tsTok) {
	if tok.kind == tsWord {
		e.stepWord(idx, tok)
		return
	}
	if tok.kind == tsSym {
		e.stepBrace(tok.val)
	}
}

func (e *tsFuncExtractor) stepWord(idx int, tok tsTok) {
	if tok.val == "class" {
		if frame, ok := enterTSClassFrame(e.toks, idx, e.depth); ok {
			e.classes = append(e.classes, frame)
		}
		return
	}
	if tok.val == "function" {
		e.parseFunctionDecl(idx, e.depth == 0)
		return
	}
	if tok.val == "const" || tok.val == "let" || tok.val == "var" {
		e.parseArrowDecl(idx, e.depth == 0)
		return
	}
	if len(e.classes) > 0 && e.depth == e.classes[len(e.classes)-1].depth+1 {
		e.parseClassMethod(idx, e.classes[len(e.classes)-1].name)
	}
}

func (e *tsFuncExtractor) stepBrace(val string) {
	if val == "{" {
		e.depth++
		return
	}
	if val != "}" {
		return
	}
	e.depth = max(0, e.depth-1)
	if len(e.classes) > 0 && e.depth == e.classes[len(e.classes)-1].depth {
		e.classes = e.classes[:len(e.classes)-1]
	}
}

func (e *tsFuncExtractor) recordFunc(spec tsFuncSpec) {
	cogStart := spec.bodyStart
	if spec.hasBrace {
		cogStart++
	}
	e.out = append(e.out, tsFunc{
		file:       e.filePath,
		scope:      fileDir(e.filePath),
		name:       spec.name,
		className:  spec.className,
		line:       spec.line,
		endLine:    e.toks[spec.bodyEnd].line,
		bodyStart:  spec.bodyStart,
		bodyEnd:    spec.bodyEnd,
		hasBrace:   spec.hasBrace,
		isTopLevel: spec.isTopLevel,
		params:     spec.params,
		cognitive:  computeTSCognitive(e.toks, cogStart, spec.bodyEnd),
	})
}

func enterTSClassFrame(toks []tsTok, idx, depth int) (tsClassFrame, bool) {
	if idx > 0 && toks[idx-1].val == "." {
		return tsClassFrame{}, false
	}
	if idx+1 >= len(toks) || toks[idx+1].kind != tsWord || findTSClassOpenBrace(toks, idx+2) < 0 {
		return tsClassFrame{}, false
	}
	return tsClassFrame{name: toks[idx+1].val, depth: depth}, true
}

func (e *tsFuncExtractor) parseFunctionDecl(idx int, isTopLevel bool) {
	cur := idx + 1
	if cur < len(e.toks) && e.toks[cur].val == "*" {
		cur++
	}
	if cur >= len(e.toks) || e.toks[cur].kind != tsWord {
		return
	}
	name := e.toks[cur].val
	cur = skipOptionalGenerics(e.toks, cur+1)
	if cur >= len(e.toks) || e.toks[cur].val != "(" {
		return
	}
	e.finishBraceFunc(tsFuncSpec{
		name:       name,
		line:       e.toks[idx].line,
		isTopLevel: isTopLevel,
	}, cur)
}

func (e *tsFuncExtractor) parseArrowDecl(idx int, isTopLevel bool) {
	if idx+2 >= len(e.toks) || e.toks[idx+1].kind != tsWord {
		return
	}
	eqIdx := idx + 2
	if eqIdx < len(e.toks) && e.toks[eqIdx].val == ":" {
		eqIdx = scanDepthZero(e.toks, eqIdx+1, "=", ";", true)
	}
	if eqIdx < 0 || e.toks[eqIdx].val != "=" {
		return
	}
	e.parseArrowRHS(tsFuncSpec{
		name:       e.toks[idx+1].val,
		line:       e.toks[idx].line,
		isTopLevel: isTopLevel,
	}, eqIdx+1)
}

func (e *tsFuncExtractor) parseArrowRHS(spec tsFuncSpec, cur int) {
	n := len(e.toks)
	if cur < n && e.toks[cur].val == "async" {
		cur++
	}
	cur = skipOptionalGenerics(e.toks, cur)
	var params int
	switch {
	case cur < n && e.toks[cur].val == "(":
		afterParen := skipBalanced(e.toks, cur, "(", ")")
		params = countTSParams(e.toks, cur, afterParen-1)
		cur = afterParen
	case cur < n && e.toks[cur].kind == tsWord && cur+1 < n && e.toks[cur+1].val == "=>":
		params = 1
		cur++
	default:
		return
	}
	if cur >= n || (e.toks[cur].val != "=>" && e.toks[cur].val != ":") {
		return
	}
	arrowIdx := scanDepthZero(e.toks[:min(n, cur+20)], cur, "=>", ";", true)
	if arrowIdx < 0 || e.toks[arrowIdx].val != "=>" || arrowIdx+1 >= n {
		return
	}
	bodyStart := arrowIdx + 1
	hasBrace := e.toks[bodyStart].val == "{"
	bodyEnd := findExprBodyEnd(e.toks, bodyStart)
	if hasBrace {
		bodyEnd = skipBalanced(e.toks, bodyStart, "{", "}") - 1
	}
	spec.bodyStart = bodyStart
	spec.bodyEnd = bodyEnd
	spec.params = params
	spec.hasBrace = hasBrace
	e.recordFunc(spec)
}

func (e *tsFuncExtractor) parseClassMethod(idx int, className string) {
	tok := e.toks[idx]
	if tsMemberModifiers[tok.val] || (tsNotMethodNames[tok.val] && tok.val != "constructor") {
		return
	}
	if idx > 0 {
		prev := e.toks[idx-1].val
		if prev == "=" || prev == ":" || prev == "." || prev == "new" || prev == "," {
			return
		}
	}
	next := skipOptionalGenerics(e.toks, idx+1)
	spec := tsFuncSpec{name: tok.val, className: className, line: tok.line}
	if next < len(e.toks) && e.toks[next].val == "=" {
		e.parseArrowRHS(spec, next+1)
		return
	}
	if next >= len(e.toks) || e.toks[next].val != "(" {
		return
	}
	e.finishBraceFunc(spec, next)
}

func (e *tsFuncExtractor) finishBraceFunc(spec tsFuncSpec, openParen int) {
	afterParen := skipBalanced(e.toks, openParen, "(", ")")
	openBrace := findTSFuncBodyBrace(e.toks, afterParen)
	if openBrace < 0 {
		return
	}
	spec.bodyStart = openBrace
	spec.bodyEnd = skipBalanced(e.toks, openBrace, "{", "}") - 1
	spec.params = countTSParams(e.toks, openParen, afterParen-1)
	spec.hasBrace = true
	e.recordFunc(spec)
}

func findTSFuncBodyBrace(toks []tsTok, start int) int {
	idx := scanDepthZero(toks[:min(len(toks), start+24)], start, "{", ";", false)
	if idx >= 0 && toks[idx].val == "{" {
		return idx
	}
	return -1
}

func findExprBodyEnd(toks []tsTok, start int) int {
	depth := 0
	for i := start; i < len(toks); i++ {
		v := toks[i].val
		if v == "(" || v == "[" || v == "{" {
			depth++
			continue
		}
		if v == ")" || v == "]" || v == "}" {
			if depth == 0 {
				return max(start, i-1)
			}
			depth--
			continue
		}
		if depth != 0 {
			continue
		}
		if v == ";" || v == "," {
			return max(start, i-1)
		}
		if i > start && toks[i].line > toks[i-1].line && startsNewTSStmt(toks[i]) {
			return i - 1
		}
	}
	return len(toks) - 1
}

func startsNewTSStmt(tok tsTok) bool {
	if tok.kind != tsWord {
		return false
	}
	switch tok.val {
	case "const", "let", "var", "function", "class", "export", "import",
		"return", "if", "for", "while", "switch", "try", "throw",
		"break", "continue", "do", "interface", "type":
		return true
	}
	return false
}

func countTSParams(toks []tsTok, openParen, closeParen int) int {
	if closeParen <= openParen+1 {
		return 0
	}
	depth := 0
	commas := 0
	hasToken := false
	for i := openParen + 1; i < closeParen; i++ {
		v := toks[i].val
		if v == "," && depth == 0 && i+1 < closeParen {
			commas++
			continue
		}
		hasToken = true
		depth = stepDelimDepth(v, depth, true, false)
	}
	if !hasToken {
		return 0
	}
	return commas + 1
}

type tsCogState struct {
	score       int
	nesting     int
	braceDepth  int
	lastBoolOp  string
	pendingNest bool
	nestBraces  []int
}

func computeTSCognitive(toks []tsTok, start, end int) int {
	var state tsCogState
	for i := start; i < end; i++ {
		state.step(toks, i)
	}
	return state.score
}

func (s *tsCogState) step(toks []tsTok, idx int) {
	tok := toks[idx]
	if s.pendingNest && idx > 0 && toks[idx-1].val == ")" && tok.line > toks[idx-1].line && tok.val != "{" {
		s.pendingNest = false
	}
	if tok.kind == tsWord {
		s.stepWord(toks, idx)
		return
	}
	if tok.val == "&&" || tok.val == "||" || tok.val == "??" {
		if tok.val != s.lastBoolOp {
			s.score++
			s.lastBoolOp = tok.val
		}
		return
	}
	if isTernaryQuestion(toks, idx) {
		s.score += 1 + s.nesting
		s.lastBoolOp = ""
		return
	}
	if tok.val == ";" {
		s.pendingNest = false
		s.lastBoolOp = ""
		return
	}
	if tok.val == "{" || tok.val == "}" {
		s.stepBrace(tok.val)
		s.lastBoolOp = ""
		return
	}
	if tok.val == "," || tok.val == ":" {
		s.lastBoolOp = ""
	}
}

func (s *tsCogState) stepWord(toks []tsTok, idx int) {
	delta, opensNest, isElse := tsKeywordCognitive(toks, idx, s.nesting)
	s.score += delta
	if opensNest {
		s.pendingNest = true
	}
	if !isElse && (delta > 0 || opensNest) {
		s.lastBoolOp = ""
	}
}

func (s *tsCogState) stepBrace(val string) {
	if val == "{" {
		s.braceDepth++
		if s.pendingNest {
			s.nestBraces = append(s.nestBraces, s.braceDepth)
			s.nesting++
			s.pendingNest = false
		}
		return
	}
	if val != "}" {
		return
	}
	if len(s.nestBraces) > 0 && s.braceDepth == s.nestBraces[len(s.nestBraces)-1] {
		s.nestBraces = s.nestBraces[:len(s.nestBraces)-1]
		s.nesting--
	}
	s.braceDepth = max(0, s.braceDepth-1)
}

func tsKeywordCognitive(toks []tsTok, idx, nesting int) (delta int, opensNest, isElse bool) {
	switch toks[idx].val {
	case "if":
		if idx > 0 && toks[idx-1].val == "else" {
			return 1, true, false
		}
		return 1 + nesting, true, false
	case "else":
		if idx+1 < len(toks) && toks[idx+1].val == "if" {
			return 0, false, true
		}
		return 1, true, true
	case "for", "while", "switch", "catch", "do":
		return 1 + nesting, true, false
	}
	return 0, false, false
}

func isTernaryQuestion(toks []tsTok, idx int) bool {
	if toks[idx].val != "?" || idx+1 >= len(toks) {
		return false
	}
	switch toks[idx+1].val {
	case ".", ":", ")", "]", ",", ";", "=":
		return false
	}
	return true
}
