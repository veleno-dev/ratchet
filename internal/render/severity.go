package render

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/veleno-dev/ratchet/internal/model"
)

var qualityRuleSet = map[string]bool{
	"forbidden-suffix":    true,
	"test-name":           true,
	"telescoping-wrapper": true,
	"file-hygiene":        true,
	"code-golf":           true,
	"func-complexity":     true,
	"func-params":         true,
	"func-tail":           true,
	"ast-clone":           true,
	"near-duplicate":      true,
	"pkg-hub":             true,
	"pkg-island":          true,
	"file-import-weight":  true,
	"churn-hotspot":       true,
	"temp-spike":          true,
	"temporal-coupling":   true,
	"ref-drop":            true,
	"ref-explosion":       true,
}

func isQualityRule(rule string) bool {
	return qualityRuleSet[rule]
}

func severityTag(v model.Violation) string {
	if v.IsWarning() {
		return "WARN"
	}
	return "FAIL"
}

func splitBySeverity(viols []model.Violation) (errs, warns []model.Violation) {
	for _, v := range viols {
		if v.IsWarning() {
			warns = append(warns, v)
		} else {
			errs = append(errs, v)
		}
	}
	return errs, warns
}

func formatViolationMessage(v model.Violation) string {
	if v.File != "" && v.Line > 0 && !strings.Contains(v.Message, v.File) {
		return fmt.Sprintf("%s:%d: %s", v.File, v.Line, v.Message)
	}
	return v.Message
}

func renderViolationsText(w io.Writer, viols []model.Violation) {
	for _, v := range viols {
		fmt.Fprintf(w, "  [%s] [%s] %s\n", severityTag(v), v.Rule, formatViolationMessage(v))
		if v.Fix != "" {
			fmt.Fprintf(w, "    FIX: %s\n", v.Fix)
		}
	}
}

func renderFuncTail(w io.Writer, tail model.FuncTailStats) {
	if tail.Count <= 0 {
		return
	}
	fmt.Fprintf(w, "func LOC: p50=%d p95=%d p99=%d max=%d (n=%d)\n",
		tail.P50, tail.P95, tail.P99, tail.Max, tail.Count)
}

func renderQualitySection(w io.Writer, viols []model.Violation) {
	var qualityViols []model.Violation
	for _, v := range viols {
		if isQualityRule(v.Rule) {
			qualityViols = append(qualityViols, v)
		}
	}
	if len(qualityViols) == 0 {
		return
	}
	fmt.Fprintf(w, "\n[quality] (%d)\n", len(qualityViols))
	renderViolationsText(w, qualityViols)
}

func renderAgentList(w io.Writer, scope, reverify string, viols []model.Violation, failOnWarn bool) {
	errors, warnings := model.CountBySeverity(viols)
	if errors == 0 && warnings == 0 {
		fmt.Fprintf(w, "RATCHET PASS (%s)\n", scope)
		return
	}
	if !model.ShouldFail(viols, failOnWarn) {
		fmt.Fprintf(w, "RATCHET PASS (%d warning(s), %s)\n\n", warnings, scope)
	} else if errors == 0 {
		fmt.Fprintf(w, "RATCHET FAIL (%d warning(s), %s)\n\n", warnings, scope)
	} else if warnings == 0 {
		fmt.Fprintf(w, "RATCHET FAIL (%d issue(s), %s)\n\n", errors, scope)
	} else {
		fmt.Fprintf(w, "RATCHET FAIL (%d error(s), %d warning(s), %s)\n\n", errors, warnings, scope)
	}
	for i, v := range viols {
		fmt.Fprintf(w, "%d. [%s] [%s] %s\n", i+1, severityTag(v), v.Rule, formatViolationMessage(v))
		if v.Fix != "" {
			fmt.Fprintf(w, "   FIX: %s\n", v.Fix)
		}
	}
	fmt.Fprintf(w, "\nRe-verify locally: %s\n", reverify)
}

func formatGHAnnotation(v model.Violation) string {
	level := "error"
	if v.IsWarning() {
		level = "warning"
	}
	var meta []string
	if v.File != "" {
		meta = append(meta, "file="+v.File)
	}
	if v.Line > 0 {
		meta = append(meta, fmt.Sprintf("line=%d", v.Line))
	}
	meta = append(meta, "title=ratchet/"+v.Rule)

	text := v.Message
	if v.Fix != "" {
		text += " | FIX: " + v.Fix
	}
	return fmt.Sprintf("::%s %s::%s", level, strings.Join(meta, ","), escapeGH(text))
}

func renderGitHub(w io.Writer, scope, reverify string, viols []model.Violation, failOnWarn bool) {
	for _, v := range viols {
		fmt.Fprintln(w, formatGHAnnotation(v))
	}
	renderAgentList(w, scope, reverify, viols, failOnWarn)

	summaryPath := os.Getenv("GITHUB_STEP_SUMMARY")
	if summaryPath == "" {
		return
	}
	f, err := os.OpenFile(summaryPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	writeStepSummary(f, scope, reverify, viols, failOnWarn)
}

func appendStepSummaryNote(note string) {
	summaryPath := os.Getenv("GITHUB_STEP_SUMMARY")
	if summaryPath == "" {
		return
	}
	f, err := os.OpenFile(summaryPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "\nnote: %s\n", note)
}

func writeStepSummary(w io.Writer, scope, reverify string, viols []model.Violation, failOnWarn bool) {
	errViols, warnViols := splitBySeverity(viols)
	if len(errViols) == 0 && len(warnViols) == 0 {
		fmt.Fprintf(w, "### ratchet: PASS (%s)\n", scope)
		return
	}
	if !model.ShouldFail(viols, failOnWarn) {
		fmt.Fprintf(w, "### ratchet: PASS (%d warning(s), %s)\n\n", len(warnViols), scope)
	} else {
		fmt.Fprintf(w, "### ratchet: FAIL — %d error(s), %d warning(s) (%s)\n\n", len(errViols), len(warnViols), scope)
	}
	writeSummarySection(w, "Errors", errViols)
	writeSummarySection(w, "Warnings", warnViols)
	fmt.Fprintf(w, "\nRe-verify locally: `%s`\n", reverify)
}

func writeSummarySection(w io.Writer, heading string, viols []model.Violation) {
	if len(viols) == 0 {
		return
	}
	fmt.Fprintf(w, "#### %s (%d)\n", heading, len(viols))
	for i, v := range viols {
		fmt.Fprintf(w, "%d. **`[%s]`** %s\n", i+1, v.Rule, formatViolationMessage(v))
		if v.Fix != "" {
			fmt.Fprintf(w, "   - **Fix:** %s\n", v.Fix)
		}
	}
}

func escapeGH(s string) string {
	s = strings.ReplaceAll(s, "%", "%25")
	s = strings.ReplaceAll(s, "\r", "%0D")
	s = strings.ReplaceAll(s, "\n", "%0A")
	return s
}

func scanOutcomeLine(viols []model.Violation, failOnWarn bool) string {
	errors, warnings := model.CountBySeverity(viols)
	if errors == 0 && warnings == 0 {
		return "PASS: 0 violations"
	}
	if !model.ShouldFail(viols, failOnWarn) {
		return fmt.Sprintf("PASS (%d warning(s))", warnings)
	}
	if errors == 0 {
		return fmt.Sprintf("FAIL: %d warning(s) (--fail-on-warn)", warnings)
	}
	if warnings == 0 {
		return fmt.Sprintf("FAIL: %d violation(s)", errors)
	}
	return fmt.Sprintf("FAIL: %d error(s), %d warning(s)", errors, warnings)
}

func diffOutcomeLine(viols []model.Violation, failOnWarn bool, passZero, failErrOnly string) string {
	errors, warnings := model.CountBySeverity(viols)
	if errors == 0 && warnings == 0 {
		return passZero
	}
	if !model.ShouldFail(viols, failOnWarn) {
		return fmt.Sprintf("PASS (%d warning(s)):", warnings)
	}
	if errors == 0 {
		return fmt.Sprintf("FAIL: %d warning(s) (--fail-on-warn):", warnings)
	}
	if warnings == 0 {
		return fmt.Sprintf(failErrOnly, errors)
	}
	return fmt.Sprintf("FAIL: %d error(s), %d warning(s):", errors, warnings)
}
