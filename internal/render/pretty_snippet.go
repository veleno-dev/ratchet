package render

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/veleno-dev/ratchet/internal/model"
)

type snippetStore struct {
	byPath map[string][]byte
	dir    string
	cache  map[string][]string
}

func newSnippetStore(files []model.SourceFile, dir string) *snippetStore {
	byPath := make(map[string][]byte, len(files))
	for _, f := range files {
		byPath[f.Path] = f.Data
	}
	return &snippetStore{byPath: byPath, dir: dir, cache: make(map[string][]string)}
}

func (s *snippetStore) lines(relPath string) []string {
	if relPath == "" {
		return nil
	}
	if cached, ok := s.cache[relPath]; ok {
		return cached
	}
	data, ok := s.byPath[relPath]
	if !ok && s.dir != "" {
		if raw, err := os.ReadFile(filepath.Join(s.dir, filepath.FromSlash(relPath))); err == nil {
			data, ok = raw, true
		}
	}
	if !ok {
		s.cache[relPath] = nil
		return nil
	}
	rawLines := strings.Split(string(data), "\n")
	for i, line := range rawLines {
		rawLines[i] = strings.TrimRight(line, "\r")
	}
	s.cache[relPath] = rawLines
	return rawLines
}

func (s *snippetStore) hasLine(v model.Violation) bool {
	return v.Line >= 1 && v.Line <= len(s.lines(v.File))
}

func snippetLineCount(rule string) int {
	switch rule {
	case "func-complexity", "ast-clone", "func-tail":
		return 3
	default:
		return 1
	}
}

func underlineSpan(v model.Violation, line string) (int, int) {
	sym := violationSymbol(v)
	switch v.Rule {
	case "func-complexity", "test-name", "func-tail":
		if sym != "" {
			if idx := strings.Index(line, sym); idx >= 0 {
				return utf8.RuneCountInString(line[:idx]), utf8.RuneCountInString(sym)
			}
		}
	case "func-params":
		if start, length := paramListSpan(line, sym); length > 0 {
			return start, length
		}
	}
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return 0, 0
	}
	lead := len(line) - len(strings.TrimLeft(line, " "))
	return utf8.RuneCountInString(line[:lead]), utf8.RuneCountInString(trimmed)
}

func paramListSpan(line, sym string) (int, int) {
	openIdx := -1
	if sym != "" {
		if idx := strings.Index(line, sym+"("); idx >= 0 {
			openIdx = idx + len(sym)
		}
	}
	if openIdx < 0 {
		openIdx = strings.IndexByte(line, '(')
	}
	if openIdx < 0 {
		return 0, 0
	}
	closeIdx := strings.LastIndexByte(line, ')')
	if closeIdx <= openIdx {
		return utf8.RuneCountInString(line[:openIdx]), utf8.RuneCountInString(line[openIdx:])
	}
	return utf8.RuneCountInString(line[:openIdx]), utf8.RuneCountInString(line[openIdx : closeIdx+1])
}

func formatCodeLine(raw string, maxWidth int) string {
	return truncateRight(strings.ReplaceAll(raw, "\t", "  "), maxWidth)
}

func snippetGutterWidth(endLine int) int {
	return max(3, len(strconv.Itoa(endLine)))
}
