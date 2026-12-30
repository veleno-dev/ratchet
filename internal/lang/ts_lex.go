package lang

type tsTokKind int

const (
	tsWord tsTokKind = iota
	tsStr
	tsNum
	tsSym
)

type tsTok struct {
	kind tsTokKind
	val  string
	line int
}

type tsLexer struct {
	src        string
	pos        int
	line       int
	braceDepth int
	tplStack   []int
	out        []tsTok
}

func lexTS(src string) []tsTok {
	lexer := tsLexer{src: src, line: 1}
	return lexer.lex()
}

func (l *tsLexer) lex() []tsTok {
	n := len(l.src)
	for l.pos < n {
		ch := l.src[l.pos]
		if l.skipTrivia(ch) {
			continue
		}
		if l.readLiteralOrWord(ch) {
			continue
		}
		if l.readMultiOp() {
			continue
		}
		l.readSymbol(ch)
	}
	return l.out
}

func (l *tsLexer) skipTrivia(ch byte) bool {
	if ch == '\n' {
		l.line++
		l.pos++
		return true
	}
	if ch == ' ' || ch == '\t' || ch == '\r' {
		l.pos++
		return true
	}
	if ch == '/' && l.pos+1 < len(l.src) {
		if l.src[l.pos+1] == '/' {
			l.skipLineComment()
			return true
		}
		if l.src[l.pos+1] == '*' {
			l.skipBlockComment()
			return true
		}
	}
	return false
}

func (l *tsLexer) readLiteralOrWord(ch byte) bool {
	switch {
	case ch == '/' && l.canStartRegex():
		l.readRegex()
	case ch == '\'' || ch == '"':
		l.readString(ch)
	case ch == '`':
		l.out = append(l.out, tsTok{kind: tsStr, line: l.line})
		l.pos++
		l.skipTemplateBody()
	case isTSIdentStart(ch):
		l.readWhile(tsWord, isTSIdentPart)
	case ch >= '0' && ch <= '9':
		l.readWhile(tsNum, isTSNumChar)
	default:
		return false
	}
	return true
}

func (l *tsLexer) canStartRegex() bool {
	if l.pos+1 < len(l.src) && l.src[l.pos+1] == '>' {
		return false
	}
	if len(l.out) == 0 {
		return true
	}
	prev := l.out[len(l.out)-1]
	if prev.kind == tsWord {
		switch prev.val {
		case "return", "throw", "case", "typeof", "void", "delete", "in", "of", "else", "do", "yield", "await":
			return true
		}
		return false
	}
	if prev.kind == tsStr || prev.kind == tsNum {
		return false
	}
	switch prev.val {
	case ")", "]", "}", "++", "--", "<", ">":
		return false
	}
	return true
}

func (l *tsLexer) skipLineComment() {
	l.pos += 2
	for l.pos < len(l.src) && l.src[l.pos] != '\n' {
		l.pos++
	}
}

func (l *tsLexer) skipBlockComment() {
	l.pos += 2
	for l.pos+1 < len(l.src) && !(l.src[l.pos] == '*' && l.src[l.pos+1] == '/') {
		if l.src[l.pos] == '\n' {
			l.line++
		}
		l.pos++
	}
	if l.pos+1 < len(l.src) {
		l.pos += 2
		return
	}
	if l.pos < len(l.src) && l.src[l.pos] == '\n' {
		l.line++
	}
	l.pos = len(l.src)
}

func (l *tsLexer) skipTemplateBody() {
	n := len(l.src)
	for l.pos < n {
		ch := l.src[l.pos]
		if ch == '\\' && l.pos+1 < n {
			if l.src[l.pos+1] == '\n' {
				l.line++
			}
			l.pos += 2
			continue
		}
		if ch == '`' {
			l.pos++
			return
		}
		if ch == '$' && l.pos+1 < n && l.src[l.pos+1] == '{' {
			l.pos += 2
			l.tplStack = append(l.tplStack, l.braceDepth)
			l.braceDepth++
			return
		}
		if ch == '\n' {
			l.line++
		}
		l.pos++
	}
}

func (l *tsLexer) readRegex() {
	l.pos++
	inClass := false
	n := len(l.src)
	for l.pos < n && l.src[l.pos] != '\n' {
		ch := l.src[l.pos]
		if ch == '\\' && l.pos+1 < n {
			if l.src[l.pos+1] == '\n' {
				l.line++
			}
			l.pos += 2
			continue
		}
		if ch == '[' {
			inClass = true
		} else if ch == ']' {
			inClass = false
		} else if ch == '/' && !inClass {
			l.pos++
			for l.pos < n && isASCIIAlpha(l.src[l.pos]) {
				l.pos++
			}
			break
		}
		l.pos++
	}
	l.out = append(l.out, tsTok{kind: tsStr, line: l.line})
}

func (l *tsLexer) readString(quote byte) {
	startLine := l.line
	l.pos++
	start := l.pos
	n := len(l.src)
	for l.pos < n && l.src[l.pos] != '\n' {
		if l.src[l.pos] == '\\' && l.pos+1 < n {
			if l.src[l.pos+1] == '\n' {
				l.line++
			}
			l.pos += 2
			continue
		}
		if l.src[l.pos] == quote {
			val := l.src[start:l.pos]
			l.pos++
			l.out = append(l.out, tsTok{kind: tsStr, val: val, line: startLine})
			return
		}
		l.pos++
	}
}

func (l *tsLexer) readWhile(kind tsTokKind, match func(byte) bool) {
	start := l.pos
	l.pos++
	for l.pos < len(l.src) && match(l.src[l.pos]) {
		l.pos++
	}
	l.out = append(l.out, tsTok{kind: kind, val: l.src[start:l.pos], line: l.line})
}

func (l *tsLexer) readMultiOp() bool {
	rem := l.src[l.pos:]
	if len(rem) >= 3 {
		switch rem[:3] {
		case "===", "!==":
			l.out = append(l.out, tsTok{kind: tsSym, val: rem[:3], line: l.line})
			l.pos += 3
			return true
		}
	}
	if len(rem) >= 2 {
		switch rem[:2] {
		case "&&", "||", "??", "=>", "<=", ">=", "==", "!=", "++", "--":
			l.out = append(l.out, tsTok{kind: tsSym, val: rem[:2], line: l.line})
			l.pos += 2
			return true
		}
	}
	return false
}

func (l *tsLexer) readSymbol(ch byte) {
	if ch == '{' {
		l.braceDepth++
		l.out = append(l.out, tsTok{kind: tsSym, val: "{", line: l.line})
		l.pos++
		return
	}
	if ch == '}' {
		if l.braceDepth > 0 {
			l.braceDepth--
		}
		if len(l.tplStack) > 0 && l.braceDepth == l.tplStack[len(l.tplStack)-1] {
			l.tplStack = l.tplStack[:len(l.tplStack)-1]
			l.out = append(l.out, tsTok{kind: tsStr, line: l.line})
			l.pos++
			l.skipTemplateBody()
			return
		}
		l.out = append(l.out, tsTok{kind: tsSym, val: "}", line: l.line})
		l.pos++
		return
	}
	l.out = append(l.out, tsTok{kind: tsSym, val: string(ch), line: l.line})
	l.pos++
}

func isTSIdentStart(ch byte) bool {
	return isIdentChar(ch) || ch == '$'
}

func isTSIdentPart(ch byte) bool {
	return isIdentChar(ch) || ch == '$' || (ch >= '0' && ch <= '9')
}

func isASCIIAlpha(ch byte) bool {
	return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')
}

func isTSNumChar(ch byte) bool {
	switch ch {
	case '_', '.', 'x', 'X', 'b', 'B', 'o', 'O', 'e', 'E', 'n':
		return true
	}
	return (ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')
}
