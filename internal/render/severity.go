package render

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/veleno-dev/ratchet/internal/model"
	"github.com/veleno-dev/ratchet/internal/rules"
)

func isQualityRule(rule string) bool {
	_, ok := rules.Load().Lookup(rule)
	return ok
}

func formatViolationMessage(v model.Violation) string {
	if v.File != "" && v.Line > 0 && !strings.Contains(v.Message, v.File) {
		return fmt.Sprintf("%s:%d: %s", v.File, v.Line, v.Message)
	}
	return v.Message
}

func renderViolationsText(w io.Writer, viols []model.Violation) {
	for _, v := range viols {
		fmt.Fprintf(w, "  [FAIL] [%s] %s\n", v.Rule, formatViolationMessage(v))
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

func renderAgentList(w io.Writer, scope, reverify string, viols []model.Violation) {
	if len(viols) == 0 {
		fmt.Fprintf(w, "RATCHET PASS (%s)\n", scope)
		return
	}
	fmt.Fprintf(w, "RATCHET FAIL (%d issue(s), %s)\n\n", len(viols), scope)
	for i, v := range viols {
		fmt.Fprintf(w, "%d. [FAIL] [%s] %s\n", i+1, v.Rule, formatViolationMessage(v))
		if v.Fix != "" {
			fmt.Fprintf(w, "   FIX: %s\n", v.Fix)
		}
	}
	fmt.Fprintf(w, "\nRe-verify locally: %s\n", reverify)
}

func formatGHAnnotation(v model.Violation) string {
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
	return fmt.Sprintf("::error %s::%s", strings.Join(meta, ","), escapeGH(text))
}

func renderGitHub(w io.Writer, scope, reverify string, viols []model.Violation) {
	for _, v := range viols {
		fmt.Fprintln(w, formatGHAnnotation(v))
	}
	renderAgentList(w, scope, reverify, viols)

	summaryPath := os.Getenv("GITHUB_STEP_SUMMARY")
	if summaryPath == "" {
		return
	}
	f, err := os.OpenFile(summaryPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	writeStepSummary(f, scope, reverify, viols)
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

func writeStepSummary(w io.Writer, scope, reverify string, viols []model.Violation) {
	if len(viols) == 0 {
		fmt.Fprintf(w, "### ratchet: PASS (%s)\n", scope)
		return
	}
	fmt.Fprintf(w, "### ratchet: FAIL — %d error(s) (%s)\n\n", len(viols), scope)
	fmt.Fprintf(w, "#### Errors (%d)\n", len(viols))
	for i, v := range viols {
		fmt.Fprintf(w, "%d. **`[%s]`** %s\n", i+1, v.Rule, formatViolationMessage(v))
		if v.Fix != "" {
			fmt.Fprintf(w, "   - **Fix:** %s\n", v.Fix)
		}
	}
	fmt.Fprintf(w, "\nRe-verify locally: `%s`\n", reverify)
}

func escapeGH(s string) string {
	s = strings.ReplaceAll(s, "%", "%25")
	s = strings.ReplaceAll(s, "\r", "%0D")
	s = strings.ReplaceAll(s, "\n", "%0A")
	return s
}

func scanOutcomeLine(viols []model.Violation) string {
	if len(viols) == 0 {
		return "PASS: 0 violations"
	}
	return fmt.Sprintf("FAIL: %d violation(s)", len(viols))
}

func diffOutcomeLine(viols []model.Violation, passZero, failErrOnly string) string {
	if len(viols) == 0 {
		return passZero
	}
	return fmt.Sprintf(failErrOnly, len(viols))
}
