package render

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/veleno-dev/ratchet/internal/analyze"
	"github.com/veleno-dev/ratchet/internal/model"
)

type prettyWriter struct {
	w         io.Writer
	p         palette
	width     int
	showAll   bool
	showFixes bool
}

func newPrettyWriter(w io.Writer, color, showAll, showFixes bool) prettyWriter {
	return prettyWriter{
		w:         w,
		p:         palette{color: color},
		width:     termWidth(w),
		showAll:   showAll,
		showFixes: showFixes,
	}
}

func renderScanPretty(w io.Writer, in ScanInput, color bool) error {
	pw := newPrettyWriter(w, color, in.ShowAll, in.FailOnWarn)
	rep := in.Report
	pw.banner("ratchet scan · "+in.Label, formatVerdictBadge(in.Violations, in.FailOnWarn))

	stats := fmt.Sprintf("%s files · %s prod LOC%s · %s test LOC · %s dirs",
		formatInt(rep.FileCount),
		formatInt(rep.ProdLOC),
		formatLangBreakdown(rep),
		formatInt(rep.TestLOC),
		formatInt(len(rep.AllDirs)),
	)
	fmt.Fprintln(w, pw.p.dim(truncateRight(stats, pw.width)))
	if rep.FuncTail.Count > 0 {
		tail := fmt.Sprintf("func LOC  p50 %s · p95 %s · p99 %s · max %s (%s funcs)",
			formatInt(rep.FuncTail.P50),
			formatInt(rep.FuncTail.P95),
			formatInt(rep.FuncTail.P99),
			formatInt(rep.FuncTail.Max),
			formatInt(rep.FuncTail.Count),
		)
		fmt.Fprintln(w, pw.p.dim(tail))
	}
	fmt.Fprintln(w)

	collapsed := pw.findings(in.Violations)
	pw.footer(in.Violations, in.FailOnWarn, collapsed, "")
	return nil
}

func renderDiffPretty(w io.Writer, in DiffInput, color bool) error {
	pw := newPrettyWriter(w, color, true, true)
	pw.banner(fmt.Sprintf("ratchet diff · %s → %s", in.BaseRef, in.HeadRef), formatVerdictBadge(in.Violations, in.FailOnWarn))

	locDelta := in.HeadReport.ProdLOC - in.BaseReport.ProdLOC
	dirDelta := len(in.HeadReport.AllDirs) - len(in.BaseReport.AllDirs)
	fmt.Fprintf(w, "prod LOC  %s → %s (%s)   dirs  %s → %s (%s)\n\n",
		formatInt(in.BaseReport.ProdLOC),
		formatInt(in.HeadReport.ProdLOC),
		colorSignedDelta(pw.p, locDelta),
		formatInt(len(in.BaseReport.AllDirs)),
		formatInt(len(in.HeadReport.AllDirs)),
		colorSignedDelta(pw.p, dirDelta),
	)

	pw.findings(in.Violations)
	delta := fmt.Sprintf("prod LOC %s · dirs %s", colorSignedDelta(pw.p, locDelta), colorSignedDelta(pw.p, dirDelta))
	pw.footer(in.Violations, in.FailOnWarn, false, delta)
	return nil
}

func renderWindowPretty(w io.Writer, scope string, rep analyze.WindowReport, failOnWarn, color bool) error {
	pw := newPrettyWriter(w, color, true, true)
	pw.banner("ratchet window · "+scope, formatVerdictBadge(rep.Violations, failOnWarn))

	locDelta := rep.ProdLOCHead - rep.ProdLOCBase
	if pw.width < 78 {
		fmt.Fprintf(w, "prod LOC  %s → %s (%s)   dirs  %s / %s\n",
			formatInt(rep.ProdLOCBase), formatInt(rep.ProdLOCHead), colorSignedDelta(pw.p, locDelta),
			colorAdded(pw.p, len(rep.NewDirs)), colorDeleted(pw.p, len(rep.DeletedDirs)))
		fmt.Fprintf(w, "churn     %s / %s (%s deletion)\n",
			colorAdded(pw.p, rep.Added), colorDeleted(pw.p, rep.Deleted), colorDelPct(pw.p, rep.DelPct))
	} else {
		fmt.Fprintf(w, "prod LOC  %s → %s (%s)   churn  %s / %s (%s)   dirs  %s / %s\n",
			formatInt(rep.ProdLOCBase),
			formatInt(rep.ProdLOCHead),
			colorSignedDelta(pw.p, locDelta),
			colorAdded(pw.p, rep.Added),
			colorDeleted(pw.p, rep.Deleted),
			colorDelPct(pw.p, rep.DelPct),
			colorAdded(pw.p, len(rep.NewDirs)),
			colorDeleted(pw.p, len(rep.DeletedDirs)),
		)
	}
	if rep.PRNote != "" {
		for _, line := range wrapText("note: "+rep.PRNote, pw.width) {
			fmt.Fprintln(w, pw.p.dim(line))
		}
	}
	fmt.Fprintln(w)

	pw.findings(rep.Violations)
	delta := fmt.Sprintf("churn %s / %s (%s del)", colorAdded(pw.p, rep.Added), colorDeleted(pw.p, rep.Deleted), colorDelPct(pw.p, rep.DelPct))
	pw.footer(rep.Violations, failOnWarn, false, delta)
	return nil
}

func (pw prettyWriter) banner(title, badgePlain string) {
	writeBanner(pw.w, pw.p, title, badgePlain, pw.width)
}

func writeBanner(w io.Writer, p palette, title, badgePlain string, width int) {
	titleLen := utf8.RuneCountInString(title)
	badgeLen := utf8.RuneCountInString(badgePlain)
	gap := width - titleLen - badgeLen
	if gap < 2 {
		fmt.Fprintf(w, "%s  %s\n", p.boldCyan(title), styleBadge(p, badgePlain))
	} else {
		fmt.Fprintf(w, "%s%s%s\n", p.boldCyan(title), strings.Repeat(" ", gap), styleBadge(p, badgePlain))
	}
	fmt.Fprintln(w, p.dim(strings.Repeat("─", width)))
}

func formatVerdictBadge(viols []model.Violation, failOnWarn bool) string {
	errors, warnings := model.CountBySeverity(viols)
	prefix := "PASS"
	if model.ShouldFail(viols, failOnWarn) {
		prefix = "FAIL"
	}
	if errors == 0 && warnings == 0 {
		return prefix + " · clean"
	}
	return fmt.Sprintf("%s · %d err · %d warn", prefix, errors, warnings)
}

func styleBadge(p palette, badge string) string {
	if strings.HasPrefix(badge, "FAIL") || strings.HasPrefix(badge, "ALERT") {
		return p.boldRed(badge)
	}
	return p.boldGreen(badge)
}

func (pw prettyWriter) findings(viols []model.Violation) bool {
	if len(viols) == 0 {
		fmt.Fprintln(pw.w, pw.p.green("✓ No violations found."))
		fmt.Fprintln(pw.w)
		return false
	}
	errViols, warnViols := splitBySeverity(viols)
	collapsed := false
	if len(errViols) > 0 {
		if len(warnViols) > 0 {
			fmt.Fprintf(pw.w, "%s %s\n\n", pw.p.boldRed("Errors"), pw.p.dim(fmt.Sprintf("(%d)", len(errViols))))
		}
		if pw.renderCategoryGroups(errViols, true) {
			collapsed = true
		}
	}
	if len(warnViols) > 0 {
		if len(errViols) > 0 {
			fmt.Fprintf(pw.w, "%s %s\n\n", pw.p.boldYellow("Warnings"), pw.p.dim(fmt.Sprintf("(%d)", len(warnViols))))
		}
		if pw.renderCategoryGroups(warnViols, false) {
			collapsed = true
		}
	}
	return collapsed
}

func (pw prettyWriter) footer(viols []model.Violation, failOnWarn, collapsed bool, extra string) {
	fmt.Fprintln(pw.w, pw.p.dim(strings.Repeat("─", pw.width)))
	errors, warnings := model.CountBySeverity(viols)
	status := pw.p.boldGreen("PASS")
	if model.ShouldFail(viols, failOnWarn) {
		status = pw.p.boldRed("FAIL")
	}
	line := fmt.Sprintf("%s  %s", status, formatSummaryCounts(errors, warnings, failOnWarn))
	if extra != "" {
		line += "  ·  " + extra
	}
	fmt.Fprintln(pw.w, line)
	if collapsed {
		fmt.Fprintln(pw.w, pw.p.dim("Tip: --all (expand all) · ratchet ui (browser)"))
	} else if warnings > 0 || errors > 0 {
		fmt.Fprintln(pw.w, pw.p.dim("Tip: ratchet ui (browser) · --format agent (fixes)"))
	}
}

func formatSummaryCounts(errors, warnings int, failOnWarn bool) string {
	switch {
	case errors == 0 && warnings == 0:
		return "0 violations"
	case errors == 0 && failOnWarn:
		return fmt.Sprintf("%d warning(s), --fail-on-warn", warnings)
	case errors == 0:
		return fmt.Sprintf("%d warning(s)", warnings)
	case warnings == 0:
		return fmt.Sprintf("%d error(s)", errors)
	default:
		return fmt.Sprintf("%d error(s), %d warning(s)", errors, warnings)
	}
}

func formatLangBreakdown(rep model.Report) string {
	var parts []string
	for _, lang := range []model.Lang{model.LangGo, model.LangTS, model.LangPy, model.LangGD, model.LangCPP} {
		if n := rep.ProdLOCByLang[lang]; n > 0 {
			parts = append(parts, fmt.Sprintf("%s %s", lang, formatInt(n)))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return " (" + strings.Join(parts, " · ") + ")"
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

func extractRuleCapHint(rule, msg string) string {
	if rule == "test-name" {
		return ""
	}
	capNum := extractMaxCap(msg)
	switch rule {
	case "func-complexity":
		if capNum != "" {
			return "cognitive complexity, max " + capNum
		}
		return "cognitive complexity"
	case "func-params":
		if capNum != "" {
			return "max " + capNum
		}
		return "parameters"
	case "file-import-weight":
		if capNum != "" {
			return "max " + capNum + " symbols"
		}
		return "distinct symbols"
	}
	if capNum != "" {
		return "max " + capNum
	}
	return ""
}

func extractMaxCap(msg string) string {
	idx := strings.LastIndex(msg, "(max ")
	if idx < 0 {
		return ""
	}
	rest := msg[idx+5:]
	end := strings.IndexByte(rest, ')')
	if end <= 0 {
		return ""
	}
	return strings.TrimSpace(rest[:end])
}

func extractSymbolName(v model.Violation) string {
	switch v.Rule {
	case "func-complexity", "func-params":
		if idx := strings.LastIndex(v.Target, ":"); idx >= 0 && idx+1 < len(v.Target) {
			return v.Target[idx+1:]
		}
		if fields := strings.Fields(trimLocationPrefix(v)); len(fields) > 0 {
			return fields[0]
		}
	}
	return ""
}

func formatLocation(v model.Violation) string {
	if v.File != "" {
		if v.Line > 0 {
			return fmt.Sprintf("%s:%d", v.File, v.Line)
		}
		return v.File
	}
	if strings.TrimSpace(v.Target) != "" {
		return v.Target
	}
	return "repo"
}

func trimLocationPrefix(v model.Violation) string {
	msg := strings.TrimSpace(v.Message)
	msg = strings.TrimPrefix(msg, formatLocation(v)+": ")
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

func compactSingleDetail(v model.Violation) string {
	msg := trimLocationPrefix(v)
	switch v.Rule {
	case "test-name":
		if rest, ok := strings.CutPrefix(msg, "test name "); ok {
			if name, _, found := strings.Cut(rest, " is too verbose"); found {
				return name
			}
		}
	case "ast-clone":
		msg = strings.TrimPrefix(msg, "structural AST clone ")
		msg = strings.Replace(msg, " matches ", " ≈ ", 1)
		if v.File != "" {
			msg = strings.Replace(msg, "≈ "+v.File+":", "≈ :", 1)
		}
	}
	return msg
}

func compactLineList(items []model.Violation) string {
	var lines []string
	for _, v := range items {
		if v.Line > 0 {
			lines = append(lines, strconv.Itoa(v.Line))
		}
	}
	if len(lines) == 0 {
		return ""
	}
	if len(lines) > 5 {
		return fmt.Sprintf("lines %s, +%d", strings.Join(lines[:4], ", "), len(lines)-4)
	}
	return "lines " + strings.Join(lines, ", ")
}

func formatMetricValue(v model.Violation) string {
	if v.Head <= 0 {
		return "—"
	}
	val := formatInt(v.Head)
	switch v.Rule {
	case "func-complexity":
		if capNum := extractMaxCap(v.Message); capNum != "" {
			return val + "/" + capNum
		}
		return val + " score"
	case "func-params":
		return val + " params"
	case "file-import-weight":
		if capNum := extractMaxCap(v.Message); capNum != "" {
			return val + "/" + capNum + " imports"
		}
		return val + " imports"
	case "file-loc", "cmd-loc":
		return val + " LOC"
	default:
		return val
	}
}

func colorMetricValue(p palette, rule string, val int, isErr bool, padded string) string {
	if isErr || (rule == "func-complexity" && val >= 40) {
		return p.boldRed(padded)
	}
	return p.boldYellow(padded)
}
