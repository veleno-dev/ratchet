package lang

import (
	"path"
	"strings"

	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
	"github.com/veleno-dev/ratchet/internal/source"
)

var tsMemberModifiers = map[string]bool{
	"public": true, "private": true, "protected": true,
	"static": true, "readonly": true, "override": true,
	"abstract": true, "async": true, "get": true, "set": true,
	"declare": true,
}

var tsNotMethodNames = map[string]bool{
	"constructor": true, "if": true, "for": true, "while": true,
	"switch": true, "catch": true, "return": true, "throw": true,
	"new": true, "typeof": true, "super": true, "function": true,
}

var tsNormalizedKeywords = map[string]bool{
	"return": true, "if": true, "else": true, "for": true, "while": true,
	"switch": true, "case": true, "break": true, "continue": true, "try": true,
	"catch": true, "finally": true, "throw": true, "new": true, "await": true,
	"async": true, "const": true, "let": true, "var": true, "function": true,
	"class": true, "typeof": true, "instanceof": true, "in": true, "of": true,
	"true": true, "false": true, "null": true, "undefined": true, "this": true,
}

func extractTSResult(files []model.SourceFile, cfg config.Config) Result {
	res := Result{Lang: model.LangTS}
	for _, sf := range files {
		detected, ok := source.DetectLang(sf.Path)
		if !ok || detected != model.LangTS || source.IsGenerated(sf.Path, sf.Data) {
			continue
		}
		toks := lexTS(string(sf.Data))
		fileFact := parseTSFileTokens(sf, toks)
		res.Files = append(res.Files, fileFact)
		if fileFact.IsTest {
			continue
		}
		funcs := extractTSFuncs(sf.Path, toks)
		for _, fn := range funcs {
			res.Funcs = append(res.Funcs, fn.toMetric())
		}
		res.cloneBlocks = append(res.cloneBlocks, emitTSCloneBlocks(sf.Path, toks, funcs)...)
		res.QualityFindings = append(res.QualityFindings, inspectTSQuality(sf, toks, funcs, cfg.Quality)...)
		if isTSXFile(sf.Path) {
			res.QualityFindings = append(res.QualityFindings, inspectTSXQuality(sf.Path, toks, funcs, cfg.Quality)...)
		}
	}
	return res
}

func parseTSFileTokens(sf model.SourceFile, toks []tsTok) model.FileFact {
	dir := fileDir(sf.Path)
	ff := model.FileFact{
		Path:      sf.Path,
		Dir:       dir,
		Pkg:       dir,
		Lang:      model.LangTS,
		IsTest:    source.IsTestFile(sf.Path),
		LOC:       source.CountLines(sf.Data),
		IdentRefs: map[string]int{},
	}
	n := len(toks)
	braceDepth := 0
	for i := 0; i < n; i++ {
		i, braceDepth = stepTSFileToken(&ff, dir, toks, i, braceDepth)
	}
	return ff
}

func stepTSFileToken(ff *model.FileFact, dir string, toks []tsTok, idx, braceDepth int) (int, int) {
	tok := toks[idx]
	if tok.kind == tsWord {
		if (tok.val == "import" || tok.val == "export") && braceDepth == 0 {
			scanTSImportStmt(ff, dir, toks, idx)
		} else if tok.val == "require" && isTSRequireCall(toks, idx) {
			addTSImport(ff, dir, toks[idx+2].val)
		}
		ff.IdentRefs[tok.val]++
		if tok.val == "class" {
			if endIdx, ok := tryParseTSClass(ff, dir, toks, idx); ok {
				return endIdx, braceDepth
			}
		}
		return idx, braceDepth
	}
	if tok.kind == tsSym {
		if tok.val == "{" {
			return idx, braceDepth + 1
		}
		if tok.val == "}" && braceDepth > 0 {
			return idx, braceDepth - 1
		}
	}
	return idx, braceDepth
}

func isTSRequireCall(toks []tsTok, idx int) bool {
	return idx+3 < len(toks) && toks[idx+1].val == "(" && toks[idx+2].kind == tsStr && toks[idx+3].val == ")"
}

func scanTSImportStmt(ff *model.FileFact, dir string, toks []tsTok, idx int) {
	n := len(toks)
	if toks[idx].val == "import" && idx+1 < n && toks[idx+1].kind == tsStr {
		addTSImport(ff, dir, toks[idx+1].val)
		return
	}
	for j := idx + 1; j < n && j < idx+80; j++ {
		if toks[j].kind == tsSym && toks[j].val == ";" {
			return
		}
		if toks[j].kind == tsWord && toks[j].val == "from" && j+1 < n && toks[j+1].kind == tsStr {
			addTSImport(ff, dir, toks[j+1].val)
			return
		}
	}
}

func tryParseTSClass(ff *model.FileFact, dir string, toks []tsTok, idx int) (int, bool) {
	if idx > 0 && toks[idx-1].val == "." || idx+1 >= len(toks) || toks[idx+1].kind != tsWord {
		return idx, false
	}
	openBrace := findTSClassOpenBrace(toks, idx+2)
	if openBrace < 0 {
		return idx, false
	}
	header := tsClassHeader{filePath: ff.Path, dir: dir, name: toks[idx+1].val, startLine: toks[idx].line}
	tf, endIdx := parseTSClassBody(header, toks, openBrace)
	ff.Types = append(ff.Types, tf)
	for k := idx + 1; k <= endIdx && k < len(toks); k++ {
		if toks[k].kind == tsWord {
			ff.IdentRefs[toks[k].val]++
		}
	}
	return endIdx, true
}

func findTSClassOpenBrace(toks []tsTok, start int) int {
	idx := scanDepthZero(toks, start, "{", ";", false)
	if idx >= 0 && toks[idx].val == "{" {
		return idx
	}
	return -1
}

type tsClassHeader struct {
	filePath  string
	dir       string
	name      string
	startLine int
}

func parseTSClassBody(header tsClassHeader, toks []tsTok, openBrace int) (model.TypeFact, int) {
	depth := 1
	methods := map[string]bool{}
	bodyRefs := map[string]bool{}
	endLine := toks[openBrace].line
	i := openBrace + 1
	for i < len(toks) && depth > 0 {
		tok := toks[i]
		endLine = tok.line
		if tok.kind == tsWord && tok.val != header.name {
			bodyRefs[tok.val] = true
		}
		if tok.val == "{" {
			depth++
			i++
			continue
		}
		if tok.val == "}" {
			depth--
			if depth == 0 {
				break
			}
			i++
			continue
		}
		if depth == 1 && tok.kind == tsWord && !tsMemberModifiers[tok.val] && !tsNotMethodNames[tok.val] && isTSClassMethod(toks, i, openBrace) {
			methods[tok.val] = true
		}
		i++
	}
	tf := model.TypeFact{
		Pkg:     header.dir,
		Dir:     header.dir,
		Name:    header.name,
		Lang:    model.LangTS,
		DefFile: header.filePath,
		Files:   []string{header.filePath},
		LOC:     endLine - header.startLine + 1,
	}
	for m := range methods {
		tf.Methods = append(tf.Methods, m)
	}
	for r := range bodyRefs {
		tf.BodyRefs = append(tf.BodyRefs, r)
	}
	return tf, i
}

func isTSClassMethod(toks []tsTok, idx, openBrace int) bool {
	next := skipOptionalGenerics(toks, idx+1)
	if next < len(toks) && toks[next].val == "(" {
		prev := ""
		if idx > openBrace+1 {
			prev = toks[idx-1].val
		}
		return prev != "=" && prev != ":" && prev != "." && prev != "new" && prev != ","
	}
	if next < len(toks) && toks[next].val == "=" {
		return isTSArrowField(toks, next+1)
	}
	return false
}

func isTSArrowField(toks []tsTok, start int) bool {
	k := start
	if k < len(toks) && toks[k].val == "async" {
		k++
	}
	if k >= len(toks) || toks[k].val != "(" {
		return false
	}
	afterParen := skipBalanced(toks, k, "(", ")")
	for m := afterParen; m < len(toks) && m < afterParen+12; m++ {
		if toks[m].val == "=>" {
			return true
		}
		if toks[m].val == ";" || toks[m].val == "{" {
			return false
		}
	}
	return false
}

func skipBalanced(toks []tsTok, start int, open, close string) int {
	depth := 0
	for i := start; i < len(toks); i++ {
		if toks[i].val == open {
			depth++
		} else if toks[i].val == close {
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return len(toks)
}

func skipOptionalGenerics(toks []tsTok, idx int) int {
	if idx < len(toks) && toks[idx].val == "<" {
		return skipBalanced(toks, idx, "<", ">")
	}
	return idx
}

func stepDelimDepth(val string, depth int, includeBrace, includeAngle bool) int {
	switch val {
	case "(", "[":
		return depth + 1
	case ")", "]":
		return max(0, depth-1)
	case "<":
		if includeAngle {
			return depth + 1
		}
	case ">":
		if includeAngle {
			return max(0, depth-1)
		}
	case "{":
		if includeBrace {
			return depth + 1
		}
	case "}":
		if includeBrace {
			return max(0, depth-1)
		}
	}
	return depth
}

func scanDepthZero(toks []tsTok, start int, target, stop string, includeBrace bool) int {
	depth := 0
	for i := start; i < len(toks); i++ {
		if depth == 0 && (toks[i].val == target || toks[i].val == stop) {
			return i
		}
		depth = stepDelimDepth(toks[i].val, depth, includeBrace, true)
	}
	return -1
}

func addTSImport(ff *model.FileFact, dir, spec string) {
	if spec == "" {
		return
	}
	ff.RawImports = append(ff.RawImports, spec)
	if strings.HasPrefix(spec, "./") || strings.HasPrefix(spec, "../") {
		resolved := path.Clean(path.Join(dir, spec))
		for _, ext := range []string{".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs"} {
			resolved = strings.TrimSuffix(resolved, ext)
		}
		ff.Imports = append(ff.Imports, resolved)
		return
	}
	ff.Imports = append(ff.Imports, spec)
}

func emitTSCloneBlocks(filePath string, toks []tsTok, funcs []tsFunc) []cloneBlock {
	var out []cloneBlock
	for _, fn := range funcs {
		if !fn.hasBrace || fn.bodyEnd <= fn.bodyStart+1 {
			continue
		}
		spans := splitTSStatements(toks[fn.bodyStart+1 : fn.bodyEnd])
		appendCloneSpans(filePath, toks[fn.bodyStart].line, toks[fn.bodyEnd].line, spans, &out)
	}
	return out
}

func splitTSStatements(toks []tsTok) []stmtTokenSpan {
	var out []stmtTokenSpan
	var cur []string
	startLine := 0
	endLine := 0
	depth := 0
	flush := func() {
		if len(cur) > 0 {
			out = append(out, stmtTokenSpan{line: startLine, endLine: endLine, tokens: cur})
			cur = nil
		}
	}
	for i, tok := range toks {
		if len(cur) == 0 {
			startLine = tok.line
		}
		endLine = tok.line
		cur = append(cur, normalizeTSTok(tok))
		depth = stepDelimDepth(tok.val, depth, true, false)
		if depth == 0 && (tok.val == ";" || tok.val == "}" || (i+1 < len(toks) && toks[i+1].line > tok.line && endsTSStmt(tok))) {
			flush()
		}
	}
	flush()
	return out
}

func endsTSStmt(tok tsTok) bool {
	if tok.kind == tsSym {
		return tok.val == ")" || tok.val == "]" || tok.val == "++" || tok.val == "--"
	}
	return true
}

func normalizeTSTok(tok tsTok) string {
	switch tok.kind {
	case tsStr:
		return "STR"
	case tsNum:
		return "NUM"
	case tsWord:
		if tsNormalizedKeywords[tok.val] {
			return tok.val
		}
		return "ID"
	default:
		return tok.val
	}
}
