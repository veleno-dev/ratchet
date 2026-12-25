package lang

type tsTokKind int

const (
	tsWord tsTokKind = iota
	tsStr
	tsSym
)

type tsTok struct {
	kind tsTokKind
	val  string
	line int
}

func lexTS(src string) []tsTok {
	var out []tsTok
	n := len(src)
	line := 1
	i := 0
	var tplStack []int
	braceDepth := 0

	canStartRegex := func() bool {
		if len(out) == 0 {
			return true
		}
		prev := out[len(out)-1]
		if prev.kind == tsWord {
			switch prev.val {
			case "return", "throw", "case", "typeof", "void", "delete", "in", "of", "else", "do", "yield", "await":
				return true
			}
			return false
		}
		if prev.kind == tsStr {
			return false
		}
		switch prev.val {
		case ")", "]", "++", "--":
			return false
		}
		return true
	}

	skipTemplateBody := func() {
		for i < n {
			ch := src[i]
			if ch == '\\' && i+1 < n {
				if src[i+1] == '\n' {
					line++
				}
				i += 2
				continue
			}
			if ch == '`' {
				i++
				return
			}
			if ch == '$' && i+1 < n && src[i+1] == '{' {
				i += 2
				tplStack = append(tplStack, braceDepth)
				braceDepth++
				return
			}
			if ch == '\n' {
				line++
			}
			i++
		}
	}

	for i < n {
		ch := src[i]
		if ch == '\n' {
			line++
			i++
			continue
		}
		if ch == ' ' || ch == '\t' || ch == '\r' {
			i++
			continue
		}
		if ch == '/' && i+1 < n && src[i+1] == '/' {
			i += 2
			for i < n && src[i] != '\n' {
				i++
			}
			continue
		}
		if ch == '/' && i+1 < n && src[i+1] == '*' {
			i += 2
			for i+1 < n && !(src[i] == '*' && src[i+1] == '/') {
				if src[i] == '\n' {
					line++
				}
				i++
			}
			if i+1 < n {
				i += 2
			}
			continue
		}
		if ch == '/' && canStartRegex() {
			i++
			inClass := false
			for i < n && src[i] != '\n' {
				if src[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				if src[i] == '[' {
					inClass = true
				} else if src[i] == ']' {
					inClass = false
				} else if src[i] == '/' && !inClass {
					i++
					for i < n && ((src[i] >= 'a' && src[i] <= 'z') || (src[i] >= 'A' && src[i] <= 'Z')) {
						i++
					}
					break
				}
				i++
			}
			out = append(out, tsTok{kind: tsStr, val: "", line: line})
			continue
		}
		if ch == '\'' || ch == '"' {
			q := ch
			startLine := line
			i++
			start := i
			for i < n && src[i] != '\n' {
				if src[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				if src[i] == q {
					val := src[start:i]
					i++
					out = append(out, tsTok{kind: tsStr, val: val, line: startLine})
					break
				}
				i++
			}
			continue
		}
		if ch == '`' {
			startLine := line
			i++
			out = append(out, tsTok{kind: tsStr, val: "", line: startLine})
			skipTemplateBody()
			continue
		}
		if isIdentChar(ch) {
			start := i
			i++
			for i < n && (isIdentChar(src[i]) || (src[i] >= '0' && src[i] <= '9')) {
				i++
			}
			out = append(out, tsTok{kind: tsWord, val: src[start:i], line: line})
			continue
		}
		if ch >= '0' && ch <= '9' {
			i++
			for i < n && ((src[i] >= '0' && src[i] <= '9') || src[i] == '_' || src[i] == '.' || src[i] == 'x' || src[i] == 'e') {
				i++
			}
			out = append(out, tsTok{kind: tsStr, val: "", line: line})
			continue
		}
		if ch == '=' && i+1 < n && src[i+1] == '>' {
			out = append(out, tsTok{kind: tsSym, val: "=>", line: line})
			i += 2
			continue
		}
		if ch == '{' {
			braceDepth++
			out = append(out, tsTok{kind: tsSym, val: "{", line: line})
			i++
			continue
		}
		if ch == '}' {
			if braceDepth > 0 {
				braceDepth--
			}
			if len(tplStack) > 0 && braceDepth == tplStack[len(tplStack)-1] {
				tplStack = tplStack[:len(tplStack)-1]
				i++
				skipTemplateBody()
				continue
			}
			out = append(out, tsTok{kind: tsSym, val: "}", line: line})
			i++
			continue
		}
		out = append(out, tsTok{kind: tsSym, val: string(ch), line: line})
		i++
	}
	return out
}
