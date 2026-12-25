package lang

import (
	"path"
	"strings"
	"unicode"

	"github.com/veleno-dev/ratchet/internal/model"
	"github.com/veleno-dev/ratchet/internal/source"
)

var pyIgnoredDunders = map[string]bool{
	"__init__": true, "__new__": true, "__del__": true, "__post_init__": true,
	"__repr__": true, "__str__": true, "__bytes__": true, "__format__": true,
	"__eq__": true, "__ne__": true, "__lt__": true, "__le__": true, "__gt__": true, "__ge__": true,
	"__hash__": true, "__bool__": true, "__len__": true,
	"__enter__": true, "__exit__": true, "__aenter__": true, "__aexit__": true,
}

func ExtractPy(files []model.SourceFile) []model.FileFact {
	var out []model.FileFact
	for _, sf := range files {
		l, ok := source.DetectLang(sf.Path)
		if !ok || l != model.LangPy || source.IsGenerated(sf.Path, sf.Data) {
			continue
		}
		out = append(out, parsePyFile(sf))
	}
	return out
}

func parsePyFile(sf model.SourceFile) model.FileFact {
	dir := path.Dir(sf.Path)
	if dir == "." {
		dir = ""
	}
	ff := model.FileFact{
		Path:      sf.Path,
		Dir:       dir,
		Pkg:       dir,
		Lang:      model.LangPy,
		IsTest:    source.IsTestFile(sf.Path),
		LOC:       source.CountLines(sf.Data),
		IdentRefs: map[string]int{},
	}

	lines := stripPyStringsAndComments(string(sf.Data))
	type openClass struct {
		name         string
		indent       int
		methodIndent int
		startLine    int
		lastLine     int
		methods      map[string]bool
		bodyRefs     map[string]bool
	}
	var cur *openClass
	closeClass := func() {
		if cur == nil {
			return
		}
		tf := model.TypeFact{
			Pkg:     dir,
			Dir:     dir,
			Name:    cur.name,
			Lang:    model.LangPy,
			DefFile: sf.Path,
			Files:   []string{sf.Path},
			LOC:     cur.lastLine - cur.startLine + 1,
		}
		for m := range cur.methods {
			tf.Methods = append(tf.Methods, m)
		}
		for r := range cur.bodyRefs {
			tf.BodyRefs = append(tf.BodyRefs, r)
		}
		ff.Types = append(ff.Types, tf)
		cur = nil
	}

	for idx, line := range lines {
		lineNo := idx + 1
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		indent := countIndent(line)

		if cur != nil && indent <= cur.indent {
			closeClass()
		}

		// Imports
		if strings.HasPrefix(trimmed, "import ") {
			rest := strings.TrimPrefix(trimmed, "import ")
			for _, part := range strings.Split(rest, ",") {
				mod := strings.Fields(strings.TrimSpace(part))
				if len(mod) > 0 {
					ff.RawImports = append(ff.RawImports, mod[0])
					ff.Imports = append(ff.Imports, resolvePyImport(dir, mod[0]))
				}
			}
		} else if strings.HasPrefix(trimmed, "from ") {
			if impIdx := strings.Index(trimmed, " import "); impIdx > 5 {
				mod := strings.TrimSpace(trimmed[5:impIdx])
				if mod != "" {
					ff.RawImports = append(ff.RawImports, mod)
					ff.Imports = append(ff.Imports, resolvePyImport(dir, mod))
				}
			}
		}

		// Class declaration (top-level or nested; track top-level classes cleanly)
		if strings.HasPrefix(trimmed, "class ") && cur == nil {
			name := extractIdentAfter(trimmed, "class ")
			if name != "" {
				cur = &openClass{
					name:         name,
					indent:       indent,
					methodIndent: -1,
					startLine:    lineNo,
					lastLine:     lineNo,
					methods:      map[string]bool{},
					bodyRefs:     map[string]bool{},
				}
				continue
			}
		}

		if cur != nil {
			cur.lastLine = lineNo
			defName := ""
			if strings.HasPrefix(trimmed, "def ") {
				defName = extractIdentAfter(trimmed, "def ")
			} else if strings.HasPrefix(trimmed, "async def ") {
				defName = extractIdentAfter(trimmed, "async def ")
			}
			if defName != "" {
				if cur.methodIndent < 0 || indent <= cur.methodIndent {
					cur.methodIndent = indent
					if !pyIgnoredDunders[defName] {
						cur.methods[defName] = true
					}
				}
			}
			for _, id := range extractIdents(trimmed) {
				if id != cur.name {
					cur.bodyRefs[id] = true
				}
			}
		}

		for _, id := range extractIdents(trimmed) {
			ff.IdentRefs[id]++
		}
	}
	closeClass()
	return ff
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
