package render

import (
	"cmp"
	"fmt"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/veleno-dev/ratchet/internal/model"
)

type ruleBucket struct {
	rule   string
	hasErr bool
	items  []model.Violation
}

func renderSummary(w io.Writer, viols []model.Violation, failOnWarn, color bool, ctx string) error {
	p := palette{color: color}
	writeSummaryHeader(w, p, viols, failOnWarn, ctx)
	if len(viols) == 0 {
		return nil
	}
	fmt.Fprintln(w)
	buckets := groupSummaryRules(viols)
	countW, ruleW := measureSummaryColumns(buckets)
	for _, b := range buckets {
		writeSummaryRow(w, p, b, countW, ruleW)
	}
	return nil
}

func writeSummaryHeader(w io.Writer, p palette, viols []model.Violation, failOnWarn bool, ctx string) {
	errors, warnings := model.CountBySeverity(viols)
	status := p.boldGreen("PASS")
	if model.ShouldFail(viols, failOnWarn) {
		status = p.boldRed("FAIL")
	}
	header := fmt.Sprintf("%s  %s", status, formatErrorWarnCounts(errors, warnings, failOnWarn))
	if ctx != "" {
		header += "  " + p.dim("("+ctx+")")
	}
	fmt.Fprintln(w, header)
}

func writeSummaryRow(w io.Writer, p palette, b ruleBucket, countW, ruleW int) {
	cnt := padLeft(strconv.Itoa(len(b.items)), countW)
	if b.hasErr {
		cnt = p.boldRed(cnt)
	} else {
		cnt = p.yellow(cnt)
	}
	fmt.Fprintf(w, "  %s  %s  %s\n", cnt, padRight(b.rule, ruleW), p.dim(summaryRuleContext(b.rule, b.items)))
}

func groupSummaryRules(viols []model.Violation) []ruleBucket {
	byRule := make(map[string]*ruleBucket)
	for _, v := range viols {
		b := byRule[v.Rule]
		if b == nil {
			b = &ruleBucket{rule: v.Rule}
			byRule[v.Rule] = b
		}
		if !v.IsWarning() {
			b.hasErr = true
		}
		b.items = append(b.items, v)
	}
	return sortSummaryBuckets(byRule)
}

func sortSummaryBuckets(byRule map[string]*ruleBucket) []ruleBucket {
	buckets := make([]ruleBucket, 0, len(byRule))
	for _, b := range byRule {
		slices.SortStableFunc(b.items, func(a, c model.Violation) int {
			return cmp.Or(cmp.Compare(c.Head, a.Head), cmp.Compare(a.File, c.File))
		})
		buckets = append(buckets, *b)
	}
	slices.SortFunc(buckets, func(a, b ruleBucket) int {
		return cmp.Or(compareBoolDesc(a.hasErr, b.hasErr), cmp.Compare(len(b.items), len(a.items)), cmp.Compare(a.rule, b.rule))
	})
	return buckets
}

func measureSummaryColumns(buckets []ruleBucket) (countW, ruleW int) {
	countW = 2
	for _, b := range buckets {
		countW = max(countW, len(strconv.Itoa(len(b.items))))
		ruleW = max(ruleW, utf8.RuneCountInString(b.rule))
	}
	return countW, ruleW
}

func summaryRuleContext(rule string, items []model.Violation) string {
	worst := items[0]
	if isSummaryMetricRule(rule) && worst.Head > 0 {
		label := shortMetricTarget(worst)
		val := strconv.Itoa(worst.Head)
		if capNum := extractMaxCap(worst.Message); capNum != "" {
			val += "/" + capNum
		}
		if len(items) == 1 {
			return fmt.Sprintf("%s (%s)", label, val)
		}
		return fmt.Sprintf("worst: %s (%s)", label, val)
	}
	if len(items) == 1 {
		return violationFileKey(worst)
	}
	files := make(map[string]bool)
	for _, v := range items {
		files[violationFileKey(v)] = true
	}
	if len(files) == 1 {
		return violationFileKey(worst)
	}
	return fmt.Sprintf("%d files", len(files))
}

func isSummaryMetricRule(rule string) bool {
	switch rule {
	case "func-complexity", "func-params", "file-import-weight", "file-loc", "cmd-loc":
		return true
	default:
		return false
	}
}

func shortMetricTarget(v model.Violation) string {
	if v.Rule == "func-complexity" || v.Rule == "func-params" {
		if sym := violationSymbol(v); sym != "" {
			return sym
		}
	}
	if v.File != "" {
		return path.Base(v.File)
	}
	return path.Base(v.Target)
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

func formatErrorWarnCounts(errors, warnings int, failOnWarn bool) string {
	if errors == 0 && warnings == 0 {
		return "0 violations"
	}
	out := fmt.Sprintf("%d %s · %d %s", errors, pluralWord(errors, "error", "errors"), warnings, pluralWord(warnings, "warning", "warnings"))
	if errors == 0 && failOnWarn {
		out += " (--fail-on-warn)"
	}
	return out
}
