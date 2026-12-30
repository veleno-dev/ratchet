package lang

import (
	"path"
	"strings"
	"unicode"

	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
	"github.com/veleno-dev/ratchet/internal/source"
)

func extractPyResult(files []model.SourceFile, cfg config.Config) Result {
	res := Result{Lang: model.LangPy}
	for _, sf := range files {
		detected, ok := source.DetectLang(sf.Path)
		if !ok || detected != model.LangPy || source.IsGenerated(sf.Path, sf.Data) {
			continue
		}
		lines := stripPyStringsAndComments(string(sf.Data))
		fact := parsePyFileFromLines(sf, lines)
		res.Files = append(res.Files, fact)
		if fact.IsTest {
			continue
		}
		module := parsePyModule(sf.Path, lines)
		res.Funcs = append(res.Funcs, module.funcMetrics()...)
		res.cloneBlocks = append(res.cloneBlocks, module.cloneBlocks()...)
		res.QualityFindings = append(res.QualityFindings, extractPyQuality(sf, module, cfg)...)
	}
	return res
}

var pyIgnoredDunders = map[string]bool{
	"__init__": true, "__new__": true, "__del__": true, "__post_init__": true,
	"__repr__": true, "__str__": true, "__bytes__": true, "__format__": true,
	"__eq__": true, "__ne__": true, "__lt__": true, "__le__": true, "__gt__": true, "__ge__": true,
	"__hash__": true, "__bool__": true, "__len__": true,
	"__enter__": true, "__exit__": true, "__aenter__": true, "__aexit__": true,
}

type openPyClass struct {
	name         string
	indent       int
	methodIndent int
	startLine    int
	lastLine     int
	methods      map[string]bool
	bodyRefs     map[string]bool
}

type pyFileParser struct {
	dir  string
	path string
	fact model.FileFact
	cur  *openPyClass
}

func parsePyFileFromLines(sf model.SourceFile, lines []string) model.FileFact {
	dir := fileDir(sf.Path)
	parser := &pyFileParser{
		dir:  dir,
		path: sf.Path,
		fact: model.FileFact{
			Path:      sf.Path,
			Dir:       dir,
			Pkg:       dir,
			Lang:      model.LangPy,
			IsTest:    source.IsTestFile(sf.Path),
			LOC:       source.CountLines(sf.Data),
			IdentRefs: map[string]int{},
		},
	}
	for idx, line := range lines {
		parser.parseLine(line, idx+1)
	}
	parser.closeClass()
	return parser.fact
}

func (p *pyFileParser) parseLine(line string, lineNo int) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return
	}
	indent := countIndent(line)
	if p.cur != nil && indent <= p.cur.indent {
		p.closeClass()
	}
	p.recordImport(trimmed)
	if p.tryOpenClass(trimmed, indent, lineNo) {
		return
	}
	if p.cur != nil {
		p.recordClassLine(trimmed, indent, lineNo)
	}
	for _, id := range extractIdents(trimmed) {
		p.fact.IdentRefs[id]++
	}
}

func (p *pyFileParser) closeClass() {
	if p.cur == nil {
		return
	}
	tf := model.TypeFact{
		Pkg:     p.dir,
		Dir:     p.dir,
		Name:    p.cur.name,
		Lang:    model.LangPy,
		DefFile: p.path,
		Files:   []string{p.path},
		LOC:     p.cur.lastLine - p.cur.startLine + 1,
	}
	for m := range p.cur.methods {
		tf.Methods = append(tf.Methods, m)
	}
	for r := range p.cur.bodyRefs {
		tf.BodyRefs = append(tf.BodyRefs, r)
	}
	p.fact.Types = append(p.fact.Types, tf)
	p.cur = nil
}

func (p *pyFileParser) recordImport(trimmed string) {
	if strings.HasPrefix(trimmed, "import ") {
		rest := strings.TrimPrefix(trimmed, "import ")
		for _, part := range strings.Split(rest, ",") {
			mod := strings.Fields(strings.TrimSpace(part))
			if len(mod) > 0 {
				p.fact.RawImports = append(p.fact.RawImports, mod[0])
				p.fact.Imports = append(p.fact.Imports, resolvePyImport(p.dir, mod[0]))
			}
		}
		return
	}
	if !strings.HasPrefix(trimmed, "from ") {
		return
	}
	impIdx := strings.Index(trimmed, " import ")
	if impIdx <= 5 {
		return
	}
	mod := strings.TrimSpace(trimmed[5:impIdx])
	if mod == "" {
		return
	}
	p.fact.RawImports = append(p.fact.RawImports, mod)
	p.fact.Imports = append(p.fact.Imports, resolvePyImport(p.dir, mod))
}

func (p *pyFileParser) tryOpenClass(trimmed string, indent, lineNo int) bool {
	if !strings.HasPrefix(trimmed, "class ") || p.cur != nil {
		return false
	}
	name := extractIdentAfter(trimmed, "class ")
	if name == "" {
		return false
	}
	p.cur = &openPyClass{
		name:         name,
		indent:       indent,
		methodIndent: -1,
		startLine:    lineNo,
		lastLine:     lineNo,
		methods:      map[string]bool{},
		bodyRefs:     map[string]bool{},
	}
	return true
}

func (p *pyFileParser) recordClassLine(trimmed string, indent, lineNo int) {
	p.cur.lastLine = lineNo
	if defName := pyDefName(trimmed); defName != "" {
		if p.cur.methodIndent < 0 || indent <= p.cur.methodIndent {
			p.cur.methodIndent = indent
			if !pyIgnoredDunders[defName] {
				p.cur.methods[defName] = true
			}
		}
	}
	for _, id := range extractIdents(trimmed) {
		if id != p.cur.name {
			p.cur.bodyRefs[id] = true
		}
	}
}

func pyDefName(trimmed string) string {
	if strings.HasPrefix(trimmed, "def ") {
		return extractIdentAfter(trimmed, "def ")
	}
	if strings.HasPrefix(trimmed, "async def ") {
		return extractIdentAfter(trimmed, "async def ")
	}
	return ""
}

// stripPyStringsAndComments replaces string literal interiors and '#' comments with spaces,
// preserving line count and indentation.
func stripPyStringsAndComments(src string) []string {
	var b strings.Builder
	b.Grow(len(src))
	n := len(src)
	i := 0
	inTriple := byte(0) // '"' or '\''
	for i < n {
		ch := src[i]
		if inTriple != 0 {
			if i+2 < n && src[i] == inTriple && src[i+1] == inTriple && src[i+2] == inTriple {
				b.WriteString("   ")
				i += 3
				inTriple = 0
				continue
			}
			if ch == '\\' && i+1 < n && src[i+1] != '\n' {
				b.WriteString("  ")
				i += 2
				continue
			}
			if ch == '\n' {
				b.WriteByte('\n')
			} else {
				b.WriteByte(' ')
			}
			i++
			continue
		}
		if ch == '#' {
			for i < n && src[i] != '\n' {
				i++
			}
			continue
		}
		if (ch == '"' || ch == '\'') && i+2 < n && src[i+1] == ch && src[i+2] == ch {
			inTriple = ch
			b.WriteString("   ")
			i += 3
			continue
		}
		if ch == '"' || ch == '\'' {
			q := ch
			b.WriteByte(' ')
			i++
			for i < n && src[i] != '\n' {
				if src[i] == '\\' && i+1 < n && src[i+1] != '\n' {
					b.WriteString("  ")
					i += 2
					continue
				}
				if src[i] == q {
					b.WriteByte(' ')
					i++
					break
				}
				b.WriteByte(' ')
				i++
			}
			continue
		}
		b.WriteByte(ch)
		i++
	}
	return strings.Split(b.String(), "\n")
}

func resolvePyImport(dir, mod string) string {
	if strings.HasPrefix(mod, ".") {
		dots := 0
		for dots < len(mod) && mod[dots] == '.' {
			dots++
		}
		base := dir
		for i := 1; i < dots; i++ {
			if base == "" || base == "." {
				base = ""
				break
			}
			base = path.Dir(base)
			if base == "." {
				base = ""
			}
		}
		rest := strings.ReplaceAll(mod[dots:], ".", "/")
		if rest == "" {
			return base
		}
		if base == "" {
			return path.Clean(rest)
		}
		return path.Clean(base + "/" + rest)
	}
	return strings.ReplaceAll(mod, ".", "/")
}

func countIndent(line string) int {
	n := 0
	for i := 0; i < len(line); i++ {
		if line[i] == ' ' {
			n++
		} else if line[i] == '\t' {
			n += 4
		} else {
			break
		}
	}
	return n
}

func extractIdentAfter(s, prefix string) string {
	rest := strings.TrimSpace(strings.TrimPrefix(s, prefix))
	i := 0
	for i < len(rest) && (isIdentChar(rest[i]) || (i > 0 && rest[i] >= '0' && rest[i] <= '9')) {
		i++
	}
	return rest[:i]
}

func isIdentChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_' || b == '$'
}

func extractIdents(s string) []string {
	var out []string
	i := 0
	for i < len(s) {
		r := rune(s[i])
		if unicode.IsLetter(r) || s[i] == '_' || s[i] == '$' {
			start := i
			i++
			for i < len(s) && (isIdentChar(s[i]) || (s[i] >= '0' && s[i] <= '9')) {
				i++
			}
			out = append(out, s[start:i])
		} else {
			i++
		}
	}
	return out
}

var pyKeywords = map[string]bool{
	"def": true, "async": true, "return": true, "if": true, "elif": true, "else": true,
	"for": true, "while": true, "try": true, "except": true, "finally": true, "with": true,
	"as": true, "in": true, "not": true, "and": true, "or": true, "is": true,
	"pass": true, "break": true, "continue": true, "raise": true, "yield": true, "await": true,
	"import": true, "from": true, "class": true, "lambda": true, "assert": true, "del": true,
	"global": true, "nonlocal": true, "None": true, "True": true, "False": true,
}

func tokenizePyStmt(text string) []string {
	var tokens []string
	for i := 0; i < len(text); {
		if text[i] == ' ' || text[i] == '\t' {
			i++
			continue
		}
		tok, next := nextPyToken(text, i)
		tokens = append(tokens, tok)
		i = next
	}
	return tokens
}

func nextPyToken(text string, i int) (string, int) {
	ch := text[i]
	if unicode.IsLetter(rune(ch)) || ch == '_' {
		return scanPyWordToken(text, i)
	}
	if ch >= '0' && ch <= '9' {
		for i < len(text) && ((text[i] >= '0' && text[i] <= '9') || text[i] == '.') {
			i++
		}
		return "NUM", i
	}
	if i+1 < len(text) && isTwoCharPyOp(text[i:i+2]) {
		return text[i : i+2], i + 2
	}
	return string(ch), i + 1
}

func scanPyWordToken(text string, start int) (string, int) {
	i := start + 1
	for i < len(text) && (isIdentChar(text[i]) || (text[i] >= '0' && text[i] <= '9')) {
		i++
	}
	word := text[start:i]
	if pyKeywords[word] {
		return word, i
	}
	return "ID", i
}

func isTwoCharPyOp(op string) bool {
	switch op {
	case "==", "!=", "<=", ">=", "+=", "-=", "*=", "/=", "//", "**", "->":
		return true
	default:
		return false
	}
}
