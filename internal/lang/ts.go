package lang

import (
	"path"
	"strings"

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

func ExtractTS(files []model.SourceFile) []model.FileFact {
	var out []model.FileFact
	for _, sf := range files {
		l, ok := source.DetectLang(sf.Path)
		if !ok || l != model.LangTS || source.IsGenerated(sf.Path, sf.Data) {
			continue
		}
		out = append(out, parseTSFile(sf))
	}
	return out
}

func parseTSFile(sf model.SourceFile) model.FileFact {
	dir := path.Dir(sf.Path)
	if dir == "." {
		dir = ""
	}
	ff := model.FileFact{
		Path:      sf.Path,
		Dir:       dir,
		Pkg:       dir,
		Lang:      model.LangTS,
		IsTest:    source.IsTestFile(sf.Path),
		LOC:       source.CountLines(sf.Data),
		IdentRefs: map[string]int{},
	}

	toks := lexTS(string(sf.Data))
	n := len(toks)
	braceDepth := 0

	for i := 0; i < n; i++ {
		t := toks[i]

		if t.kind == tsWord && (t.val == "import" || t.val == "export") && braceDepth == 0 {
			if t.val == "import" && i+1 < n && toks[i+1].kind == tsStr {
				addTSImport(&ff, dir, toks[i+1].val)
			} else {
				for j := i + 1; j < n && j < i+80; j++ {
					if toks[j].kind == tsSym && toks[j].val == ";" {
						break
					}
					if toks[j].kind == tsWord && toks[j].val == "from" && j+1 < n && toks[j+1].kind == tsStr {
						addTSImport(&ff, dir, toks[j+1].val)
						break
					}
				}
			}
		}
		if t.kind == tsWord && t.val == "require" && i+3 < n &&
			toks[i+1].val == "(" && toks[i+2].kind == tsStr && toks[i+3].val == ")" {
			addTSImport(&ff, dir, toks[i+2].val)
		}

		if t.kind == tsWord {
			ff.IdentRefs[t.val]++
		}

		if t.kind == tsWord && t.val == "class" {
			if i > 0 && toks[i-1].kind == tsSym && toks[i-1].val == "." {
				continue
			}
			if i+1 < n && toks[i+1].kind == tsWord {
				cname := toks[i+1].val
				j := i + 2
				angle := 0
				for j < n {
					if toks[j].kind == tsSym {
						if toks[j].val == "<" {
							angle++
						} else if toks[j].val == ">" && angle > 0 {
							angle--
						} else if toks[j].val == "{" && angle == 0 {
							break
						} else if toks[j].val == ";" && angle == 0 {
							j = n
							break
						}
					}
					j++
				}
				if j < n && toks[j].val == "{" {
					tf, endIdx := parseTSClassBody(sf.Path, dir, cname, t.line, toks, j)
					ff.Types = append(ff.Types, tf)
					for k := i + 1; k <= endIdx && k < n; k++ {
						if toks[k].kind == tsWord {
							ff.IdentRefs[toks[k].val]++
						}
					}
					i = endIdx
					continue
				}
			}
		}

		if t.kind == tsSym {
			if t.val == "{" {
				braceDepth++
			} else if t.val == "}" && braceDepth > 0 {
				braceDepth--
			}
		}
	}

	return ff
}

func parseTSClassBody(filePath, dir, name string, startLine int, toks []tsTok, openBrace int) (model.TypeFact, int) {
	depth := 1
	methods := map[string]bool{}
	bodyRefs := map[string]bool{}
	endLine := toks[openBrace].line

	i := openBrace + 1
	for i < len(toks) && depth > 0 {
		t := toks[i]
		endLine = t.line

		if t.kind == tsWord && t.val != name {
			bodyRefs[t.val] = true
		}

		if t.kind == tsSym {
			if t.val == "{" {
				depth++
				i++
				continue
			}
			if t.val == "}" {
				depth--
				if depth == 0 {
					break
				}
				i++
				continue
			}
		}

		if depth == 1 && t.kind == tsWord {
			if tsMemberModifiers[t.val] {
				i++
				continue
			}
			if !tsNotMethodNames[t.val] {
				next := i + 1
				if next < len(toks) && toks[next].val == "<" {
					next = skipBalanced(toks, next, "<", ">")
				}
				if next < len(toks) && toks[next].val == "(" {
					prev := ""
					if i > openBrace+1 {
						prev = toks[i-1].val
					}
					if prev != "=" && prev != ":" && prev != "." && prev != "new" && prev != "," {
						methods[t.val] = true
					}
				} else if next < len(toks) && toks[next].val == "=" {
					k := next + 1
					if k < len(toks) && toks[k].val == "async" {
						k++
					}
					if k < len(toks) && toks[k].val == "(" {
						afterParen := skipBalanced(toks, k, "(", ")")
						for m := afterParen; m < len(toks) && m < afterParen+12; m++ {
							if toks[m].val == "=>" {
								methods[t.val] = true
								break
							}
							if toks[m].val == ";" || toks[m].val == "{" {
								break
							}
						}
					}
				}
			}
		}
		i++
	}

	tf := model.TypeFact{
		Pkg:     dir,
		Dir:     dir,
		Name:    name,
		Lang:    model.LangTS,
		DefFile: filePath,
		Files:   []string{filePath},
		LOC:     endLine - startLine + 1,
	}
	for m := range methods {
		tf.Methods = append(tf.Methods, m)
	}
	for r := range bodyRefs {
		tf.BodyRefs = append(tf.BodyRefs, r)
	}
	return tf, i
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
