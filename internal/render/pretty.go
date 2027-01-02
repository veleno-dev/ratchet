package render

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/veleno-dev/ratchet/internal/analyze"
	"github.com/veleno-dev/ratchet/internal/model"
)

const (
	maxTargetWidth = 42
	maxRuleWidth   = 24
	statusWidth    = 6
)

type violationRow struct {
	target  string
	rule    string
	detail  string
	fix     string
	isError bool
}

type ruleCount struct {
	rule  string
	count int
}

func renderScanPretty(w io.Writer, in ScanInput, color bool) error {
	p := palette{color: color}
	rep := in.Report
	header := fmt.Sprintf("%s  %s files · %s prod LOC%s · %s test LOC · %s dirs",
		p.boldCyan("Scanning "+in.Label),
		formatInt(rep.FileCount),
		formatInt(rep.ProdLOC),
		formatLangBreakdown(rep),
		formatInt(rep.TestLOC),
		formatInt(len(rep.AllDirs)),
	)
	fmt.Fprintln(w, header)
	if rep.FuncTail.Count > 0 {
		tail := fmt.Sprintf("func LOC  p50 %s · p95 %s · p99 %s · max %s  (n=%s)",
			formatInt(rep.FuncTail.P50),
			formatInt(rep.FuncTail.P95),
			formatInt(rep.FuncTail.P99),
			formatInt(rep.FuncTail.Max),
			formatInt(rep.FuncTail.Count),
		)
		fmt.Fprintln(w, p.dim(tail))
	}
	fmt.Fprintln(w)
	renderViolationTable(w, p, in.Violations, in.FailOnWarn)
	renderPrettySummary(w, p, in.Violations, in.FailOnWarn, "")
	return nil
}

func renderDiffPretty(w io.Writer, in DiffInput, color bool) error {
	p := palette{color: color}
	locDelta := in.HeadReport.ProdLOC - in.BaseReport.ProdLOC
	dirDelta := len(in.HeadReport.AllDirs) - len(in.BaseReport.AllDirs)
	fmt.Fprintf(w, "%s\n", p.boldCyan(fmt.Sprintf("Diffing %s → %s", in.BaseRef, in.HeadRef)))
	fmt.Fprintf(w, "prod LOC  %s → %s (%s) · dirs  %s → %s (%s)\n\n",
		formatInt(in.BaseReport.ProdLOC),
		formatInt(in.HeadReport.ProdLOC),
		colorSignedDelta(p, locDelta),
		formatInt(len(in.BaseReport.AllDirs)),
		formatInt(len(in.HeadReport.AllDirs)),
		colorSignedDelta(p, dirDelta),
	)
	renderViolationTable(w, p, in.Violations, true)
	deltaLine := fmt.Sprintf("Delta: %s prod LOC · %s dirs",
		colorSignedDelta(p, locDelta),
		colorSignedDelta(p, dirDelta),
	)
	renderPrettySummary(w, p, in.Violations, in.FailOnWarn, deltaLine)
	return nil
}

func renderWindowPretty(w io.Writer, scope string, rep analyze.WindowReport, failOnWarn, color bool) error {
	p := palette{color: color}
	locDelta := rep.ProdLOCHead - rep.ProdLOCBase
	fmt.Fprintf(w, "%s\n", p.boldCyan("Window  "+scope))
	fmt.Fprintf(w, "prod LOC  %s → %s (%s) · %s / %s (%s) · dirs  %s / %s\n",
		formatInt(rep.ProdLOCBase),
		formatInt(rep.ProdLOCHead),
		colorSignedDelta(p, locDelta),
		colorAdded(p, rep.Added),
		colorDeleted(p, rep.Deleted),
		colorDelPct(p, rep.DelPct),
		colorAdded(p, len(rep.NewDirs)),
		colorDeleted(p, len(rep.DeletedDirs)),
	)
	if rep.PRNote != "" {
		fmt.Fprintln(w, p.dim("note: "+rep.PRNote))
	}
	fmt.Fprintln(w)
	renderViolationTable(w, p, rep.Violations, true)
	deltaLine := fmt.Sprintf("Delta: %s prod LOC · %s / %s (%s deletion)",
		colorSignedDelta(p, locDelta),
		colorAdded(p, rep.Added),
		colorDeleted(p, rep.Deleted),
		colorDelPct(p, rep.DelPct),
	)
	renderPrettySummary(w, p, rep.Violations, failOnWarn, deltaLine)
	return nil
}

func renderViolationTable(w io.Writer, p palette, viols []model.Violation, showWarnFixes bool) {
	if len(viols) == 0 {
		fmt.Fprintln(w, "  "+p.green("✓ no violations"))
		fmt.Fprintln(w)
		return
	}
	rows := buildViolationRows(viols)
	targetWidth, ruleWidth, detailWidth := measureViolationColumns(rows)
	header := fmt.Sprintf("%s  %s  %s  %s",
		padRight("Status", statusWidth),
		padRight("Target", targetWidth),
		padRight("Rule", ruleWidth),
		"Detail",
	)
	sepWidth := statusWidth + targetWidth + ruleWidth + detailWidth + 6
	fmt.Fprintln(w, p.bold(header))
	fmt.Fprintln(w, p.dim(strings.Repeat("─", sepWidth)))

	indent := strings.Repeat(" ", statusWidth+2)
	for _, row := range rows {
		statusPlain := padRight("! warn", statusWidth)
		statusText := p.yellow(statusPlain)
		if row.isError {
			statusPlain = padRight("✗ fail", statusWidth)
			statusText = p.boldRed(statusPlain)
		}
		targetText := padRight(trimPrefixPath(row.target, targetWidth), targetWidth)
		ruleText := p.cyan(padRight(trimPrefixPath(row.rule, ruleWidth), ruleWidth))
		fmt.Fprintf(w, "%s  %s  %s  %s\n", statusText, targetText, ruleText, row.detail)
		if row.fix != "" && (row.isError || showWarnFixes) {
			fmt.Fprintf(w, "%s%s\n", indent, p.dim("└─ fix: "+row.fix))
		}
	}
	fmt.Fprintln(w)
}

func buildViolationRows(viols []model.Violation) []violationRow {
	errViols, warnViols := splitBySeverity(viols)
	ordered := make([]model.Violation, 0, len(viols))
	ordered = append(ordered, errViols...)
	ordered = append(ordered, warnViols...)
	rows := make([]violationRow, 0, len(ordered))
	for _, v := range ordered {
		target, detail := splitTargetAndDetail(v)
		rows = append(rows, violationRow{
			target:  target,
			rule:    v.Rule,
			detail:  detail,
			fix:     v.Fix,
			isError: !v.IsWarning(),
		})
	}
	return rows
}

func splitTargetAndDetail(v model.Violation) (target, detail string) {
	detail = v.Message
	if v.File == "" {
		if strings.TrimSpace(v.Target) != "" {
			return v.Target, strings.TrimPrefix(detail, v.Target+": ")
		}
		return "—", detail
	}
	if v.Line > 0 {
		target = fmt.Sprintf("%s:%d", v.File, v.Line)
		detail = strings.TrimPrefix(detail, target+": ")
		detail = strings.TrimPrefix(detail, v.File+": ")
		return target, detail
	}
	detail = strings.TrimPrefix(detail, v.File+": ")
	return v.File, detail
}

func measureViolationColumns(rows []violationRow) (targetWidth, ruleWidth, detailWidth int) {
	targetWidth = utf8.RuneCountInString("Target")
	ruleWidth = utf8.RuneCountInString("Rule")
	detailWidth = utf8.RuneCountInString("Detail")
	for _, row := range rows {
		tw := utf8.RuneCountInString(row.target)
		if tw > targetWidth {
			targetWidth = tw
		}
		rw := utf8.RuneCountInString(row.rule)
		if rw > ruleWidth {
			ruleWidth = rw
		}
		dw := utf8.RuneCountInString(row.detail)
		if dw > detailWidth {
			detailWidth = dw
		}
	}
	if targetWidth > maxTargetWidth {
		targetWidth = maxTargetWidth
	}
	if ruleWidth > maxRuleWidth {
		ruleWidth = maxRuleWidth
	}
	if detailWidth > 60 {
		detailWidth = 60
	}
	return targetWidth, ruleWidth, detailWidth
}

func renderPrettySummary(w io.Writer, p palette, viols []model.Violation, failOnWarn bool, deltaLine string) {
	errors, warnings := model.CountBySeverity(viols)
	failed := model.ShouldFail(viols, failOnWarn)
	fmt.Fprintln(w, p.bold("Summary:"))
	status := p.boldGreen("PASS")
	if failed {
		status = p.boldRed("FAIL")
	}
	counts := formatSummaryCounts(errors, warnings, failOnWarn)
	fmt.Fprintf(w, "  Status: %s (%s)\n", status, counts)
	if len(viols) > 0 {
		ruleMap := make(map[string]int)
		for _, v := range viols {
			ruleMap[v.Rule]++
		}
		fmt.Fprintf(w, "  Rules:  %s\n", formatRuleSummary(ruleMap))
	}
	if deltaLine != "" {
		fmt.Fprintf(w, "  %s\n", deltaLine)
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

func formatRuleSummary(counts map[string]int) string {
	if len(counts) == 0 {
		return "—"
	}
	items := make([]ruleCount, 0, len(counts))
	for rule, count := range counts {
		items = append(items, ruleCount{rule: rule, count: count})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].count != items[j].count {
			return items[i].count > items[j].count
		}
		return items[i].rule < items[j].rule
	})
	parts := make([]string, 0, len(items))
	for _, item := range items {
		parts = append(parts, fmt.Sprintf("%s ×%d", item.rule, item.count))
	}
	return strings.Join(parts, " · ")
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
