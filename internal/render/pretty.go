package render

import (
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/veleno-dev/ratchet/internal/analyze"
	"github.com/veleno-dev/ratchet/internal/model"
)

type fileGroup struct {
	file   string
	hasErr bool
	items  []model.Violation
}

type fileListLayout struct {
	lineW  int
	msgCol int
	ruleW  int
}

func renderScanPretty(w io.Writer, in ScanInput, color bool) error {
	renderFileViolations(w, palette{color: color}, in.Violations, in.FailOnWarn, "")
	return nil
}

func renderDiffPretty(w io.Writer, in DiffInput, color bool) error {
	p := palette{color: color}
	locDelta := in.HeadReport.ProdLOC - in.BaseReport.ProdLOC
	ctx := fmt.Sprintf("%s → %s, prod LOC %s", in.BaseRef, in.HeadRef, colorSignedDelta(p, locDelta))
	renderFileViolations(w, p, in.Violations, in.FailOnWarn, ctx)
	return nil
}

func renderWindowPretty(w io.Writer, scope string, rep analyze.WindowReport, failOnWarn, color bool) error {
	p := palette{color: color}
	ctx := fmt.Sprintf("%s, %s / %s, %s del", scope, colorAdded(p, rep.Added), colorDeleted(p, rep.Deleted), colorDelPct(p, rep.DelPct))
	if rep.PRNote != "" {
		fmt.Fprintln(w, p.dim("note: "+rep.PRNote))
	}
	renderFileViolations(w, p, rep.Violations, failOnWarn, ctx)
	return nil
}

func renderFileViolations(w io.Writer, p palette, viols []model.Violation, failOnWarn bool, ctx string) {
	if len(viols) == 0 {
		line := p.boldGreen("PASS") + "  0 errors"
		if ctx != "" {
			line += "  " + p.dim("("+ctx+")")
		}
		fmt.Fprintln(w, line)
		return
	}
	groups := groupViolationsByFile(viols)
	layout := measureFileListLayout(groups, termWidth(w))
	for _, g := range groups {
		fmt.Fprintln(w, p.boldCyan(g.file))
		for _, v := range g.items {
			writeViolationRow(w, p, v, layout)
		}
		fmt.Fprintln(w)
	}
	writeFileListFooter(w, p, viols, failOnWarn, fileFooterInfo{files: len(groups), ctx: ctx})
}

type fileFooterInfo struct {
	files int
	ctx   string
}

func writeViolationRow(w io.Writer, p palette, v model.Violation, layout fileListLayout) {
	lineNum := "-"
	if v.Line > 0 {
		lineNum = strconv.Itoa(v.Line)
	}
	sev := p.boldRed("FAIL")
	if v.IsWarning() {
		sev = p.yellow("WARN")
	}
	lines := wrapText(humanMessage(v), layout.msgCol)
	if len(lines) == 0 {
		lines = []string{""}
	}
	first := padRight(lines[0], layout.msgCol)
	rule := p.dim(truncateRight(v.Rule, layout.ruleW))
	fmt.Fprintf(w, "  %s  %s  %s  %s\n", p.dim(padLeft(lineNum, layout.lineW)), sev, first, rule)
	indent := strings.Repeat(" ", 2+layout.lineW+2+4+2)
	for _, extra := range lines[1:] {
		fmt.Fprintf(w, "%s%s\n", indent, extra)
	}
}

func writeFileListFooter(w io.Writer, p palette, viols []model.Violation, failOnWarn bool, info fileFooterInfo) {
	errors, warnings := model.CountBySeverity(viols)
	status := p.boldGreen("PASS")
	if model.ShouldFail(viols, failOnWarn) {
		status = p.boldRed("FAIL")
	}
	filesWord := pluralWord(info.files, "file", "files")
	line := fmt.Sprintf("%s  %s in %d %s", status, formatCompactCounts(errors, warnings, failOnWarn), info.files, filesWord)
	if info.ctx != "" {
		line += "  " + p.dim("("+info.ctx+")")
	}
	fmt.Fprintln(w, line)
}

func groupViolationsByFile(viols []model.Violation) []fileGroup {
	byFile := make(map[string]*fileGroup)
	for _, v := range viols {
		key := violationFileKey(v)
		g := byFile[key]
		if g == nil {
			g = &fileGroup{file: key}
			byFile[key] = g
		}
		if !v.IsWarning() {
			g.hasErr = true
		}
		g.items = append(g.items, v)
	}
	return sortFileGroups(byFile)
}

func sortFileGroups(byFile map[string]*fileGroup) []fileGroup {
	groups := make([]fileGroup, 0, len(byFile))
	for _, g := range byFile {
		sort.SliceStable(g.items, func(i, j int) bool {
			if g.items[i].Line != g.items[j].Line {
				return g.items[i].Line < g.items[j].Line
			}
			return g.items[i].Rule < g.items[j].Rule
		})
		groups = append(groups, *g)
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].hasErr != groups[j].hasErr {
			return groups[i].hasErr
		}
		return groups[i].file < groups[j].file
	})
	return groups
}

func measureFileListLayout(groups []fileGroup, width int) fileListLayout {
	lineW := 3
	ruleW := 0
	maxMsg := 0
	for _, g := range groups {
		lineW, ruleW, maxMsg = scanGroupWidths(g.items, lineW, ruleW, maxMsg)
	}
	if ruleW > 22 {
		ruleW = 22
	}
	avail := max(24, width-2-lineW-2-4-2-2-ruleW)
	msgCol := max(24, min(maxMsg, avail))
	return fileListLayout{lineW: lineW, msgCol: msgCol, ruleW: ruleW}
}

func scanGroupWidths(items []model.Violation, lineW, ruleW, maxMsg int) (int, int, int) {
	for _, v := range items {
		if v.Line > 0 {
			lineW = max(lineW, len(strconv.Itoa(v.Line)))
		}
		ruleW = max(ruleW, utf8.RuneCountInString(v.Rule))
		maxMsg = max(maxMsg, utf8.RuneCountInString(humanMessage(v)))
	}
	return lineW, ruleW, maxMsg
}

func violationFileKey(v model.Violation) string {
	if v.File != "" {
		return v.File
	}
	if strings.TrimSpace(v.Target) != "" {
		return v.Target
	}
	return "repo"
}

func humanMessage(v model.Violation) string {
	msg := stripLocationPrefix(v)
	switch v.Rule {
	case "func-complexity":
		return strings.Replace(msg, " has cognitive complexity ", ": complexity ", 1)
	case "func-params":
		msg = strings.Replace(msg, " has ", ": ", 1)
		return strings.Replace(msg, " parameters ", " params ", 1)
	case "file-import-weight":
		msg = strings.TrimPrefix(msg, "uses ")
		return strings.Replace(msg, " distinct imported symbols ", " imported symbols ", 1)
	case "ast-clone":
		return compactCloneMessage(v.File, msg)
	case "test-name":
		return compactTestNameMessage(msg)
	}
	return msg
}

func compactCloneMessage(file, msg string) string {
	msg = strings.TrimPrefix(msg, "structural AST clone ")
	if file != "" {
		msg = strings.Replace(msg, "matches "+file+":", "matches :", 1)
	}
	return "duplicate block " + msg
}

func compactTestNameMessage(msg string) string {
	if _, reason, ok := strings.Cut(msg, " is too verbose "); ok {
		return "verbose test name " + simplifyParens(reason)
	}
	return msg
}

func stripLocationPrefix(v model.Violation) string {
	msg := strings.TrimSpace(v.Message)
	if v.File != "" && v.Line > 0 {
		msg = strings.TrimPrefix(msg, fmt.Sprintf("%s:%d: ", v.File, v.Line))
	}
	if v.File != "" {
		msg = strings.TrimPrefix(msg, v.File+": ")
		msg = strings.TrimPrefix(msg, v.File+" ")
	}
	if v.Target != "" {
		msg = strings.TrimPrefix(msg, v.Target+": ")
		msg = strings.TrimPrefix(msg, v.Target+" ")
	}
	return strings.TrimSpace(msg)
}

func simplifyParens(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		inner := s[1 : len(s)-1]
		inner = strings.ReplaceAll(inner, " (", ", ")
		inner = strings.ReplaceAll(inner, ")", "")
		return "(" + inner + ")"
	}
	return s
}

func formatCompactCounts(errors, warnings int, failOnWarn bool) string {
	errWord := pluralWord(errors, "error", "errors")
	warnWord := pluralWord(warnings, "warning", "warnings")
	switch {
	case errors == 0 && warnings == 0:
		return "0 errors"
	case errors == 0 && failOnWarn:
		return fmt.Sprintf("%d %s (--fail-on-warn)", warnings, warnWord)
	case errors == 0:
		return fmt.Sprintf("%d %s", warnings, warnWord)
	case warnings == 0:
		return fmt.Sprintf("%d %s", errors, errWord)
	default:
		return fmt.Sprintf("%d %s, %d %s", errors, errWord, warnings, warnWord)
	}
}

func pluralWord(n int, singular, plural string) string {
	if n == 1 {
		return singular
	}
	return plural
}

func writeBanner(w io.Writer, p palette, title, badgePlain string, width int) {
	titleLen := utf8.RuneCountInString(title)
	badgeLen := utf8.RuneCountInString(badgePlain)
	gap := width - titleLen - badgeLen
	badgeStyled := p.boldGreen(badgePlain)
	if strings.HasPrefix(badgePlain, "FAIL") || strings.HasPrefix(badgePlain, "ALERT") {
		badgeStyled = p.boldRed(badgePlain)
	}
	if gap < 2 {
		fmt.Fprintf(w, "%s  %s\n", p.boldCyan(title), badgeStyled)
	} else {
		fmt.Fprintf(w, "%s%s%s\n", p.boldCyan(title), strings.Repeat(" ", gap), badgeStyled)
	}
	fmt.Fprintln(w, p.dim(strings.Repeat("─", width)))
}

func colorSignedDelta(p palette, delta int) string {
	if delta == 0 {
		return p.dim("0")
	}
	if delta < 0 {
		return p.green(formatInt(delta))
	}
	text := "+" + formatInt(delta)
	if delta >= 500 {
		return p.red(text)
	}
	return p.yellow(text)
}

func colorAdded(p palette, added int) string {
	if added == 0 {
		return p.dim("+0")
	}
	return p.yellow("+" + formatInt(added))
}

func colorDeleted(p palette, deleted int) string {
	if deleted == 0 {
		return p.dim("-0")
	}
	return p.green("-" + formatInt(deleted))
}

func colorDelPct(p palette, pct int) string {
	text := fmt.Sprintf("%d%%", pct)
	if pct >= 30 {
		return p.green(text)
	}
	if pct >= 15 {
		return p.yellow(text)
	}
	return p.red(text)
}
