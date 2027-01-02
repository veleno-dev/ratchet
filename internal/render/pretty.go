package render

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/veleno-dev/ratchet/internal/model"
)

type diagRenderOpts struct {
	viols      []model.Violation
	files      []model.SourceFile
	sourceDir  string
	failOnWarn bool
	ctx        string
}

var staticRuleHeadlines = map[string]string{
	"file-import-weight": "excess imported symbols",
	"test-name":          "verbose test name",
	"pkg-island":         "disconnected file islands",
	"pkg-hub":            "high coupling hub",
	"file-loc":           "oversized file",
	"cmd-loc":            "oversized command",
	"silent-catch":       "silent error handling",
	"suppress-growth":    "new linter suppression",
}

func renderScanPretty(w io.Writer, in ScanInput, color bool) error {
	renderDiagnostics(w, palette{color: color}, diagRenderOpts{
		viols: in.Violations, files: in.Files, sourceDir: in.SourceDir, failOnWarn: in.FailOnWarn,
	})
	return nil
}

func renderDiffPretty(w io.Writer, in DiffInput, color bool) error {
	p := palette{color: color}
	ctx := fmt.Sprintf("%s → %s, prod LOC %s", in.BaseRef, in.HeadRef, colorSignedDelta(p, in.HeadReport.ProdLOC-in.BaseReport.ProdLOC))
	renderDiagnostics(w, p, diagRenderOpts{
		viols: in.Violations, files: in.Files, sourceDir: in.SourceDir, failOnWarn: in.FailOnWarn, ctx: ctx,
	})
	return nil
}

func renderWindowPretty(w io.Writer, scope string, in WindowInput, color bool) error {
	p := palette{color: color}
	rep := in.Report
	ctx := fmt.Sprintf("%s, %s / %s, %s del", scope, colorAdded(p, rep.Added), colorDeleted(p, rep.Deleted), colorDelPct(p, rep.DelPct))
	if rep.PRNote != "" {
		fmt.Fprintln(w, p.dim("note: "+rep.PRNote))
	}
	renderDiagnostics(w, p, diagRenderOpts{
		viols: rep.Violations, files: in.Files, sourceDir: in.SourceDir, failOnWarn: in.FailOnWarn, ctx: ctx,
	})
	return nil
}

func renderDiagnostics(w io.Writer, p palette, opts diagRenderOpts) {
	if len(opts.viols) == 0 {
		line := p.boldGreen("PASS") + "  0 errors"
		if opts.ctx != "" {
			line += "  " + p.dim("("+opts.ctx+")")
		}
		fmt.Fprintln(w, line)
		return
	}
	ordered := slices.Clone(opts.viols)
	slices.SortStableFunc(ordered, func(a, b model.Violation) int {
		return cmp.Or(compareBoolDesc(!a.IsWarning(), !b.IsWarning()), cmp.Compare(violationFileKey(a), violationFileKey(b)), cmp.Compare(a.Line, b.Line), cmp.Compare(a.Rule, b.Rule))
	})
	store := newSnippetStore(opts.files, opts.sourceDir)
	width := termWidth(w)
	prevSnippet := false
	for i, v := range ordered {
		hasSnippet := store.hasLine(v)
		if i > 0 && (prevSnippet || hasSnippet) {
			fmt.Fprintln(w)
		}
		writeDiagnostic(w, p, v, store, width)
		prevSnippet = hasSnippet
	}
	fmt.Fprintln(w)
	writeDiagFooter(w, p, ordered, opts.failOnWarn, opts.ctx)
}

func compareBoolDesc(a, b bool) int {
	if a == b {
		return 0
	}
	if a {
		return -1
	}
	return 1
}

func writeDiagnostic(w io.Writer, p palette, v model.Violation, store *snippetStore, width int) {
	sev := p.boldRed("FAIL")
	if v.IsWarning() {
		sev = p.yellow("WARN")
	}
	loc := violationFileKey(v)
	if v.Line > 0 {
		loc += ":" + strconv.Itoa(v.Line)
	}
	fmt.Fprintf(w, "%s  %s %s  %s\n", sev, p.boldCyan(loc+":"), diagnosticHeadline(v), p.dim("["+v.Rule+"]"))
	if !store.hasLine(v) {
		return
	}
	lines := store.lines(v.File)
	endLine := min(len(lines), v.Line+snippetLineCount(v.Rule)-1)
	gutterW := snippetGutterWidth(endLine)
	maxCodeW := max(24, width-gutterW-5)
	first := formatCodeLine(lines[v.Line-1], maxCodeW)
	fmt.Fprintf(w, "  %s %s %s\n", p.dim(padLeft(strconv.Itoa(v.Line), gutterW)), p.dim("|"), first)
	if start, length := underlineSpan(v, first); length > 0 {
		carets := strings.Repeat("^", length)
		if v.IsWarning() {
			carets = p.yellow(carets)
		} else {
			carets = p.boldRed(carets)
		}
		fmt.Fprintf(w, "  %s %s %s%s\n", strings.Repeat(" ", gutterW), p.dim("|"), strings.Repeat(" ", start), carets)
	}
	for ln := v.Line + 1; ln <= endLine; ln++ {
		fmt.Fprintf(w, "  %s %s %s\n", p.dim(padLeft(strconv.Itoa(ln), gutterW)), p.dim("|"), p.dim(formatCodeLine(lines[ln-1], maxCodeW)))
	}
}

func writeDiagFooter(w io.Writer, p palette, viols []model.Violation, failOnWarn bool, ctx string) {
	errors, warnings := model.CountBySeverity(viols)
	status := p.boldGreen("PASS")
	if model.ShouldFail(viols, failOnWarn) {
		status = p.boldRed("FAIL")
	}
	seen := make(map[string]bool)
	for _, v := range viols {
		seen[violationFileKey(v)] = true
	}
	line := fmt.Sprintf("%s  %s in %d %s", status, formatCompactCounts(errors, warnings, failOnWarn), len(seen), pluralWord(len(seen), "file", "files"))
	if ctx != "" {
		line += "  " + p.dim("("+ctx+")")
	}
	fmt.Fprintln(w, line)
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

func violationSymbol(v model.Violation) string {
	msg := stripLocationPrefix(v)
	if sym, _, ok := strings.Cut(msg, " has "); ok && isIdentLike(sym) {
		return sym
	}
	if rest, ok := strings.CutPrefix(msg, "test name "); ok {
		if sym, _, ok := strings.Cut(rest, " is "); ok && isIdentLike(sym) {
			return sym
		}
	}
	if idx := strings.LastIndexByte(v.Target, ':'); idx >= 0 && idx+1 < len(v.Target) && isIdentLike(v.Target[idx+1:]) {
		return v.Target[idx+1:]
	}
	return ""
}

func isIdentLike(s string) bool { return s != "" && !strings.ContainsAny(s, " \t/") }

func diagnosticHeadline(v model.Violation) string {
	if text, ok := staticRuleHeadlines[v.Rule]; ok {
		return text
	}
	sym := violationSymbol(v)
	switch v.Rule {
	case "func-complexity":
		return namedHeadline(sym, `function %q is complex`, "complex function")
	case "func-params":
		return namedHeadline(sym, `function %q has excess parameters`, "excess parameters")
	case "func-tail":
		return namedHeadline(sym, `oversized function %q`, "function length tail grew")
	case "ast-clone":
		return cloneHeadline(v.File, stripLocationPrefix(v))
	case "code-golf":
		return "code golf: " + stripLocationPrefix(v)
	default:
		return stripLocationPrefix(v)
	}
}

func namedHeadline(sym, withName, fallback string) string {
	if sym != "" {
		return fmt.Sprintf(withName, sym)
	}
	return fallback
}

func cloneHeadline(file, msg string) string {
	if _, other, ok := strings.Cut(msg, " matches "); ok {
		if file != "" && strings.HasPrefix(other, file+":") {
			other = ":" + strings.TrimPrefix(other, file+":")
		}
		return "duplicate block matches " + other
	}
	return "duplicate block"
}

func stripLocationPrefix(v model.Violation) string {
	msg := strings.TrimSpace(v.Message)
	if v.File != "" && v.Line > 0 {
		msg = strings.TrimPrefix(msg, fmt.Sprintf("%s:%d: ", v.File, v.Line))
	}
	if v.File != "" {
		msg = strings.TrimPrefix(strings.TrimPrefix(msg, v.File+": "), v.File+" ")
	}
	if v.Target != "" {
		msg = strings.TrimPrefix(strings.TrimPrefix(msg, v.Target+": "), v.Target+" ")
	}
	return strings.TrimSpace(msg)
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
	gap := width - utf8.RuneCountInString(title) - utf8.RuneCountInString(badgePlain)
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
	if delta >= 500 {
		return p.red("+" + formatInt(delta))
	}
	return p.yellow("+" + formatInt(delta))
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
