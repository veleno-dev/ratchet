package render

import (
	"io"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	defaultPrettyWidth = 86
	minPrettyWidth     = 64
	maxPrettyWidth     = 90
)

func isTTY(w io.Writer) bool {
	file, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := file.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

func termWidth(w io.Writer) int {
	width := 0
	if raw := strings.TrimSpace(os.Getenv("COLUMNS")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			width = parsed
		}
	}
	if width == 0 {
		if file, ok := w.(*os.File); ok {
			width = fdTermWidth(file)
		}
	}
	if width == 0 {
		return defaultPrettyWidth
	}
	if width < minPrettyWidth {
		return minPrettyWidth
	}
	if width > maxPrettyWidth {
		return maxPrettyWidth
	}
	return width
}

func UseColor(w io.Writer) bool {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("CI") != "" || os.Getenv("GITHUB_ACTIONS") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	return isTTY(w)
}

func StyleANSI(color bool, code, text string) string {
	if !color || text == "" {
		return text
	}
	return "\x1b[" + code + "m" + text + "\x1b[0m"
}

func resolveFormat(w io.Writer, format string) string {
	switch format {
	case "", "text":
		if isTTY(w) && os.Getenv("CI") == "" && os.Getenv("GITHUB_ACTIONS") == "" && os.Getenv("TERM") != "dumb" {
			return "pretty"
		}
		return "plain"
	default:
		return format
	}
}

func prettyColor() bool {
	return os.Getenv("NO_COLOR") == ""
}

type palette struct {
	color bool
}

func (p palette) wrap(code, text string) string { return StyleANSI(p.color, code, text) }

func (p palette) bold(text string) string       { return p.wrap("1", text) }
func (p palette) dim(text string) string        { return p.wrap("2", text) }
func (p palette) red(text string) string        { return p.wrap("31", text) }
func (p palette) green(text string) string      { return p.wrap("32", text) }
func (p palette) yellow(text string) string     { return p.wrap("33", text) }
func (p palette) cyan(text string) string       { return p.wrap("36", text) }
func (p palette) boldRed(text string) string    { return p.wrap("1;31", text) }
func (p palette) boldGreen(text string) string  { return p.wrap("1;32", text) }
func (p palette) boldYellow(text string) string { return p.wrap("1;33", text) }
func (p palette) boldCyan(text string) string   { return p.wrap("1;36", text) }

func formatInt(n int) string {
	negative := n < 0
	if negative {
		n = -n
	}
	raw := strconv.Itoa(n)
	if len(raw) <= 3 {
		if negative {
			return "-" + raw
		}
		return raw
	}
	var out strings.Builder
	lead := len(raw) % 3
	if lead > 0 {
		out.WriteString(raw[:lead])
	}
	for i := lead; i < len(raw); i += 3 {
		if out.Len() > 0 {
			out.WriteByte(',')
		}
		out.WriteString(raw[i : i+3])
	}
	if negative {
		return "-" + out.String()
	}
	return out.String()
}

func padRight(text string, width int) string {
	pad := width - utf8.RuneCountInString(text)
	if pad <= 0 {
		return text
	}
	return text + strings.Repeat(" ", pad)
}

func padLeft(text string, width int) string {
	pad := width - utf8.RuneCountInString(text)
	if pad <= 0 {
		return text
	}
	return strings.Repeat(" ", pad) + text
}

func truncateRight(text string, maxWidth int) string {
	if maxWidth <= 1 || utf8.RuneCountInString(text) <= maxWidth {
		return text
	}
	runes := []rune(text)
	return string(runes[:maxWidth-1]) + "…"
}

func trimPrefixPath(text string, maxWidth int) string {
	if utf8.RuneCountInString(text) <= maxWidth || maxWidth <= 2 {
		return text
	}
	parts := strings.Split(text, "/")
	for i := 1; i < len(parts); i++ {
		candidate := "…/" + strings.Join(parts[i:], "/")
		if utf8.RuneCountInString(candidate) <= maxWidth {
			return candidate
		}
	}
	runes := []rune(text)
	return "…" + string(runes[len(runes)-(maxWidth-1):])
}

func wrapText(text string, width int) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if width < 20 || utf8.RuneCountInString(text) <= width {
		return []string{text}
	}
	words := strings.Fields(text)
	var lines []string
	cur := words[0]
	for _, word := range words[1:] {
		if utf8.RuneCountInString(cur)+1+utf8.RuneCountInString(word) <= width {
			cur += " " + word
			continue
		}
		lines = append(lines, cur)
		cur = word
	}
	return append(lines, cur)
}
