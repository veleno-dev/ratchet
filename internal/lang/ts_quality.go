package lang

import (
	"fmt"

	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
)

func inspectTSQuality(sf model.SourceFile, toks []tsTok, funcs []tsFunc, quality config.Quality) []model.QualityFinding {
	var out []model.QualityFinding
	for _, fn := range funcs {
		if f, ok := vowellessFinding(sf.Path, fn.scope, fn.name, fn.line); ok {
			out = append(out, f)
		}
	}
	out = append(out, scanTSSemicolonPack(sf.Path, toks)...)
	out = append(out, scanTSNestedTernary(sf.Path, toks)...)
	out = append(out, scanTSSilentCatch(sf.Path, toks)...)
	out = append(out, ScanSuppressMarkers(sf.Path, model.LangTS, sf.Data)...)
	out = append(out, scanTSCallbackDepth(sf.Path, toks, quality.MaxCallbackDepth)...)
	out = append(out, scanTSAnyLeak(sf.Path, toks)...)
	if finding, ok := scanTSExportSprawl(sf.Path, toks, quality.MaxTSExports); ok {
		out = append(out, finding)
	}
	return out
}

type tsSemiScanner struct {
	filePath     string
	toks         []tsTok
	forDepth     int
	inForHeader  bool
	parenDepth   int
	inTypeDecl   bool
	typeBrace    int
	flaggedLines map[int]bool
	out          []model.QualityFinding
}

func scanTSSemicolonPack(filePath string, toks []tsTok) []model.QualityFinding {
	scanner := tsSemiScanner{
		filePath:     filePath,
		toks:         toks,
		flaggedLines: map[int]bool{},
	}
	for i, tok := range toks {
		scanner.step(i, tok)
	}
	return scanner.out
}

func (s *tsSemiScanner) step(idx int, tok tsTok) {
	if s.stepForHeader(idx, tok) {
		return
	}
	s.stepDelims(idx, tok)
	if tok.val != ";" {
		return
	}
	if s.inTypeDecl && s.typeBrace == 0 {
		s.inTypeDecl = false
		return
	}
	s.maybeFlag(idx, tok)
}

func (s *tsSemiScanner) stepForHeader(idx int, tok tsTok) bool {
	if !s.inForHeader {
		if isTSForHeaderStart(s.toks, idx) {
			s.inForHeader = true
			return true
		}
		return false
	}
	if tok.val == "(" {
		s.forDepth++
	} else if tok.val == ")" && s.forDepth > 0 {
		s.forDepth--
		if s.forDepth == 0 {
			s.inForHeader = false
		}
	}
	return true
}

func isTSForHeaderStart(toks []tsTok, idx int) bool {
	if toks[idx].kind != tsWord || toks[idx].val != "for" {
		return false
	}
	if idx > 0 && toks[idx-1].val == "." {
		return false
	}
	if idx+1 < len(toks) && toks[idx+1].val == "(" {
		return true
	}
	return idx+2 < len(toks) && toks[idx+1].val == "await" && toks[idx+2].val == "("
}

func (s *tsSemiScanner) stepDelims(idx int, tok tsTok) {
	if tok.val == "(" {
		s.parenDepth++
		return
	}
	if tok.val == ")" && s.parenDepth > 0 {
		s.parenDepth--
		return
	}
	if isTSTypeDeclStart(s.toks, idx) {
		s.inTypeDecl = true
		s.typeBrace = 0
		return
	}
	if !s.inTypeDecl {
		return
	}
	if tok.val == "{" {
		s.typeBrace++
	} else if tok.val == "}" {
		s.typeBrace = max(0, s.typeBrace-1)
		if s.typeBrace == 0 {
			s.inTypeDecl = false
		}
	}
}

func (s *tsSemiScanner) maybeFlag(idx int, tok tsTok) {
	if s.parenDepth > 0 || s.inTypeDecl || s.flaggedLines[tok.line] {
		return
	}
	if idx+1 >= len(s.toks) || s.toks[idx+1].line != tok.line || s.toks[idx+1].val == "}" {
		return
	}
	if isTSTypeProperty(s.toks, idx+1) {
		return
	}
	s.flaggedLines[tok.line] = true
	key := s.filePath + ":semicolon"
	s.out = append(s.out, model.QualityFinding{
		Rule:    "code-golf",
		Key:     key,
		Target:  key,
		File:    s.filePath,
		Line:    tok.line,
		Message: fmt.Sprintf("%s:%d: multiple semicolon-packed statements on one line", s.filePath, tok.line),
		Fix:     "Put each statement on its own line.",
	})
}

func isTSTypeDeclStart(toks []tsTok, idx int) bool {
	tok := toks[idx]
	if tok.kind != tsWord || (tok.val != "type" && tok.val != "interface") {
		return false
	}
	if idx > 0 && (toks[idx-1].val == "." || toks[idx-1].val == ":") {
		return false
	}
	return idx+1 < len(toks) && toks[idx+1].kind == tsWord
}

func isTSTypeProperty(toks []tsTok, idx int) bool {
	if idx >= len(toks) || toks[idx].kind != tsWord {
		return false
	}
	next := idx + 1
	if next < len(toks) && toks[next].val == "?" {
		next++
	}
	return next < len(toks) && toks[next].val == ":"
}

func isTernaryHardReset(tok tsTok) bool {
	return tok.val == ";" || tok.val == "{" || tok.val == "}" || tok.val == "," || tok.val == ")"
}

func isTernarySoftReset(tok tsTok) bool {
	if tok.kind == tsStr || tok.val == "]" || tok.val == "=" {
		return true
	}
	if tok.kind != tsWord {
		return false
	}
	switch tok.val {
	case "const", "let", "var", "return", "if":
		return true
	}
	return false
}

func scanTSNestedTernary(filePath string, toks []tsTok) []model.QualityFinding {
	var out []model.QualityFinding
	var stack []int
	afterTernaryColon := false
	flaggedLines := map[int]bool{}

	for i, tok := range toks {
		if len(stack) == 0 && i > 0 && tok.line > toks[i-1].line {
			afterTernaryColon = false
		}
		if isTernaryHardReset(tok) {
			stack = stack[:0]
			afterTernaryColon = false
			continue
		}
		if isTernarySoftReset(tok) {
			afterTernaryColon = false
			continue
		}
		if isTernaryQuestion(toks, i) {
			if (len(stack) > 0 || afterTernaryColon) && !flaggedLines[tok.line] {
				flaggedLines[tok.line] = true
				key := filePath + ":nested-ternary"
				out = append(out, model.QualityFinding{
					Rule: "code-golf", Key: key, Target: key, File: filePath, Line: tok.line,
					Message: fmt.Sprintf("%s:%d: chained nested ternary expression", filePath, tok.line),
					Fix:     "Replace the nested ternary with an if/else statement or named helper.",
				})
			}
			stack = append(stack, tok.line)
			afterTernaryColon = false
			continue
		}
		if tok.val == ":" && len(stack) > 0 {
			stack = stack[:len(stack)-1]
			afterTernaryColon = true
		}
	}
	return out
}

func scanTSSilentCatch(filePath string, toks []tsTok) []model.QualityFinding {
	var out []model.QualityFinding
	n := len(toks)
	for i := 0; i < n; i++ {
		if toks[i].kind != tsWord || toks[i].val != "catch" {
			continue
		}
		cur := i + 1
		if cur < n && toks[cur].val == "(" {
			cur = skipBalanced(toks, cur, "(", ")")
		}
		if cur+1 < n && toks[cur].val == "{" && toks[cur+1].val == "}" {
			line := toks[i].line
			key := filePath + ":silent-catch"
			out = append(out, model.QualityFinding{
				Rule:    "silent-catch",
				Key:     key,
				Target:  key,
				File:    filePath,
				Line:    line,
				Message: fmt.Sprintf("%s:%d: empty catch block silently swallows error", filePath, line),
				Fix:     "Handle, log, or rethrow the caught error instead of ignoring it.",
			})
		}
	}
	return out
}

type tsCallbackTracker struct {
	filePath      string
	toks          []tsTok
	maxDepth      int
	pendingBraces map[int]bool
	cbBraces      []int
	braceDepth    int
	parenDepth    int
	flagged       bool
	out           []model.QualityFinding
}

func scanTSCallbackDepth(filePath string, toks []tsTok, maxDepth int) []model.QualityFinding {
	if maxDepth <= 0 {
		return nil
	}
	tracker := tsCallbackTracker{
		filePath:      filePath,
		toks:          toks,
		maxDepth:      maxDepth,
		pendingBraces: map[int]bool{},
	}
	for i, tok := range toks {
		tracker.step(i, tok)
	}
	return tracker.out
}

func (c *tsCallbackTracker) step(idx int, tok tsTok) {
	switch tok.val {
	case "(":
		c.parenDepth++
	case ")":
		c.parenDepth = max(0, c.parenDepth-1)
	case "=>":
		if c.parenDepth > 0 && idx+1 < len(c.toks) && c.toks[idx+1].val == "{" {
			c.pendingBraces[idx+1] = true
		}
	case "function":
		if c.parenDepth > 0 {
			if bodyIdx := inlineCallbackBodyBrace(c.toks, idx); bodyIdx >= 0 {
				c.pendingBraces[bodyIdx] = true
			}
		}
	case "{":
		c.openBrace(idx, tok.line)
	case "}":
		c.closeBrace()
	}
}

func (c *tsCallbackTracker) openBrace(idx, line int) {
	c.braceDepth++
	if !c.pendingBraces[idx] {
		return
	}
	delete(c.pendingBraces, idx)
	c.cbBraces = append(c.cbBraces, c.braceDepth)
	if len(c.cbBraces) < c.maxDepth || c.flagged {
		return
	}
	c.flagged = true
	key := c.filePath + ":callback-depth"
	c.out = append(c.out, model.QualityFinding{
		Rule:    "ts-callback-depth",
		Key:     key,
		Target:  key,
		File:    c.filePath,
		Line:    line,
		Message: fmt.Sprintf("%s:%d: callback nesting depth %d >= %d", c.filePath, line, len(c.cbBraces), c.maxDepth),
		Fix:     "Flatten nested callbacks with async/await or extracted helper functions.",
	})
}

func (c *tsCallbackTracker) closeBrace() {
	if len(c.cbBraces) > 0 && c.braceDepth == c.cbBraces[len(c.cbBraces)-1] {
		c.cbBraces = c.cbBraces[:len(c.cbBraces)-1]
		if len(c.cbBraces) < c.maxDepth {
			c.flagged = false
		}
	}
	c.braceDepth = max(0, c.braceDepth-1)
}

func inlineCallbackBodyBrace(toks []tsTok, idx int) int {
	cur := idx + 1
	if cur < len(toks) && toks[cur].kind == tsWord {
		cur++
	}
	if cur >= len(toks) || toks[cur].val != "(" {
		return -1
	}
	afterParen := skipBalanced(toks, cur, "(", ")")
	return findTSFuncBodyBrace(toks, afterParen)
}

func scanTSAnyLeak(filePath string, toks []tsTok) []model.QualityFinding {
	var out []model.QualityFinding
	n := len(toks)
	for i := 0; i+1 < n; i++ {
		tok := toks[i]
		next := toks[i+1]
		if next.kind != tsWord || next.val != "any" {
			continue
		}
		if tok.val != ":" && tok.val != "as" {
			continue
		}
		key := filePath + ":any-leak"
		out = append(out, model.QualityFinding{
			Rule:    "ts-any-leak",
			Key:     key,
			Target:  key,
			File:    filePath,
			Line:    tok.line,
			Message: fmt.Sprintf("%s:%d: explicit %q escapes type checking", filePath, tok.line, tok.val+" any"),
			Fix:     "Replace any with a specific type or unknown narrowed by a type guard.",
		})
	}
	return out
}

func scanTSExportSprawl(filePath string, toks []tsTok, maxExports int) (model.QualityFinding, bool) {
	if maxExports <= 0 {
		return model.QualityFinding{}, false
	}
	exports := countTSExports(toks)
	if exports <= maxExports {
		return model.QualityFinding{}, false
	}
	return model.QualityFinding{
		Rule:    "ts-export-sprawl",
		Key:     filePath + ":exports",
		Target:  filePath,
		File:    filePath,
		Line:    1,
		Message: fmt.Sprintf("%s exports %d symbols (max %d)", filePath, exports, maxExports),
		Fix:     "Split the module into smaller focused modules with narrower public surfaces.",
	}, true
}

func countTSExports(toks []tsTok) int {
	braceDepth := 0
	count := 0
	n := len(toks)
	for i := 0; i < n; i++ {
		tok := toks[i]
		if tok.val == "{" {
			braceDepth++
			continue
		}
		if tok.val == "}" {
			if braceDepth > 0 {
				braceDepth--
			}
			continue
		}
		if braceDepth == 0 && tok.kind == tsWord && tok.val == "export" {
			if i+1 < n && toks[i+1].val == "{" {
				count += countExportBraceItems(toks, i+1)
				continue
			}
			count++
		}
	}
	return count
}

func countExportBraceItems(toks []tsTok, openBrace int) int {
	closeBrace := skipBalanced(toks, openBrace, "{", "}") - 1
	count := 0
	expectName := true
	for i := openBrace + 1; i < closeBrace; i++ {
		tok := toks[i]
		if tok.val == "," {
			expectName = true
			continue
		}
		if expectName && tok.kind == tsWord && tok.val != "type" {
			count++
			expectName = false
		}
	}
	return count
}
