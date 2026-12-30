package lang

import (
	"fmt"
	"strings"

	"github.com/veleno-dev/ratchet/internal/model"
	"github.com/veleno-dev/ratchet/internal/rules"
)

var exemptVowellessNames = map[string]bool{
	"db": true, "fs": true, "gc": true, "md": true, "sql": true, "xml": true,
	"csv": true, "svg": true, "png": true, "pdf": true, "rpc": true, "grpc": true, "tls": true,
	"ssl": true, "ssh": true, "dns": true, "jwt": true, "http": true, "html": true, "css": true,
	"ws": true, "tx": true, "ts": true, "gd": true, "tcp": true, "smtp": true,
	"ftp": true, "ttl": true, "tz": true, "ms": true, "ns": true, "fn": true,
	"jsx": true, "tsx": true, "fmt": true, "str": true, "src": true,
	"dst": true, "cfg": true, "msg": true, "ctx": true, "cmd": true, "pkg": true,
	"cnt": true, "ptr": true,
}

func IsVowellessAbbrev(name string) bool {
	trimmed := strings.TrimLeft(name, "_")
	lower := strings.ToLower(trimmed)
	if len(lower) < 2 || len(lower) > 4 || exemptVowellessNames[lower] {
		return false
	}
	for _, r := range lower {
		if r < 'a' || r > 'z' {
			return false
		}
		if strings.ContainsRune("aeiouy", r) {
			return false
		}
	}
	return true
}

func vowellessFinding(filePath, scope, name string, line int) (model.QualityFinding, bool) {
	if !IsVowellessAbbrev(name) {
		return model.QualityFinding{}, false
	}
	trimmed := strings.TrimLeft(name, "_")
	key := scope + "." + name
	return model.QualityFinding{
		Rule:    "code-golf",
		Key:     key,
		Target:  key,
		File:    filePath,
		Line:    line,
		Message: fmt.Sprintf("function %s is a vowelless %d-char abbreviation", name, len(trimmed)),
		Fix:     fmt.Sprintf("Rename %s to a clear, full English word.", name),
	}, true
}

// ScanSuppressMarkers scans comment portions of source lines for language suppression directives declared in rules.yaml.
func ScanSuppressMarkers(filePath string, lang model.Lang, data []byte) []model.QualityFinding {
	markers := rules.Load().Suppressors(string(lang))
	if len(markers) == 0 {
		return nil
	}
	lines := strings.Split(string(data), "\n")
	var out []model.QualityFinding
	for i, raw := range lines {
		comment := extractLineComment(raw, lang)
		if comment == "" {
			continue
		}
		lower := strings.ToLower(comment)
		for _, marker := range markers {
			if strings.Contains(lower, strings.ToLower(marker)) {
				lineNo := i + 1
				out = append(out, model.QualityFinding{
					Rule:    "suppress-growth",
					Key:     fmt.Sprintf("%s:%s", filePath, strings.ToLower(marker)),
					Target:  filePath,
					File:    filePath,
					Line:    lineNo,
					Message: fmt.Sprintf("%s:%d: linter/typechecker suppression %q", filePath, lineNo, marker),
					Fix:     "Fix the underlying issue instead of adding a suppression directive.",
				})
				break
			}
		}
	}
	return out
}

type quoteState struct {
	single   bool
	double   bool
	backtick bool
}

func (q quoteState) inside() bool {
	return q.single || q.double || q.backtick
}

func (q *quoteState) toggle(ch byte, allowBacktick bool) bool {
	switch ch {
	case '\'':
		if !q.double && !q.backtick {
			q.single = !q.single
			return true
		}
	case '"':
		if !q.single && !q.backtick {
			q.double = !q.double
			return true
		}
	case '`':
		if allowBacktick && !q.single && !q.double {
			q.backtick = !q.backtick
			return true
		}
	}
	return false
}

func extractLineComment(line string, lang model.Lang) string {
	var quotes quoteState
	allowBacktick := lang != model.LangPy
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if ch == '\\' && quotes.inside() && !(lang == model.LangGo && quotes.backtick) && i+1 < len(line) {
			i++
			continue
		}
		if quotes.toggle(ch, allowBacktick) || quotes.inside() {
			continue
		}
		if isLineCommentStart(line, i, lang) {
			return line[i:]
		}
	}
	return ""
}

func isLineCommentStart(line string, idx int, lang model.Lang) bool {
	if lang == model.LangPy {
		return line[idx] == '#'
	}
	return line[idx] == '/' && idx+1 < len(line) && (line[idx+1] == '/' || line[idx+1] == '*')
}
