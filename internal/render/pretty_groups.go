package render

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/veleno-dev/ratchet/internal/model"
)

const (
	defaultRulePreviewLimit = 6
	maxRulePreviewShown     = 5
)

type categoryGroup struct {
	name  string
	rules []ruleGroup
	total int
}

type ruleGroup struct {
	rule  string
	items []model.Violation
}

type fileBucket struct {
	file  string
	items []model.Violation
}

var categoryOrder = []string{
	"Architecture",
	"Complexity & Size",
	"Structure & Coupling",
	"Duplication",
	"Contracts & Safety",
	"Naming & Style",
	"Language Rules",
}

func ruleCategory(rule string) string {
	switch {
	case rule == "func-complexity" || rule == "func-params" || rule == "func-tail":
		return "Complexity & Size"
	case rule == "pkg-hub" || rule == "pkg-island" || rule == "file-import-weight" ||
		rule == "churn-hotspot" || rule == "temp-spike" || rule == "temporal-coupling" ||
		rule == "ref-drop" || rule == "ref-explosion":
		return "Structure & Coupling"
	case rule == "ast-clone" || rule == "near-duplicate":
		return "Duplication"
	case rule == "silent-catch" || rule == "suppress-growth" || rule == "must-be-in-sync" ||
		rule == "changed-with" || rule == "append-only" || rule == "contract-digest" || rule == "stale-bless":
		return "Contracts & Safety"
	case rule == "forbidden-suffix" || rule == "telescoping-wrapper" || rule == "file-hygiene" ||
		rule == "code-golf" || rule == "test-name":
		return "Naming & Style"
	case strings.HasPrefix(rule, "ts-") || strings.HasPrefix(rule, "tsx-") || strings.HasPrefix(rule, "py-"):
		return "Language Rules"
	default:
		return "Architecture"
	}
}

func groupByRule(viols []model.Violation) []ruleGroup {
	byRule := make(map[string][]model.Violation)
	for _, v := range viols {
		byRule[v.Rule] = append(byRule[v.Rule], v)
	}
	groups := make([]ruleGroup, 0, len(byRule))
	for rule, items := range byRule {
		sortViolationsWorstFirst(items)
		groups = append(groups, ruleGroup{rule: rule, items: items})
	}
	sort.Slice(groups, func(i, j int) bool {
		if len(groups[i].items) != len(groups[j].items) {
			return len(groups[i].items) > len(groups[j].items)
		}
		return groups[i].rule < groups[j].rule
	})
	return groups
}

func groupViolationsByCategory(viols []model.Violation) []categoryGroup {
	byCat := make(map[string][]model.Violation)
	for _, v := range viols {
		cat := ruleCategory(v.Rule)
		byCat[cat] = append(byCat[cat], v)
	}
	var groups []categoryGroup
	for _, cat := range categoryOrder {
		items := byCat[cat]
		if len(items) == 0 {
			continue
		}
		groups = append(groups, categoryGroup{
			name:  cat,
			rules: groupByRule(items),
			total: len(items),
		})
	}
	return groups
}

func sortViolationsWorstFirst(items []model.Violation) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Head != items[j].Head {
			return items[i].Head > items[j].Head
		}
		if items[i].File != items[j].File {
			return items[i].File < items[j].File
		}
		return items[i].Line < items[j].Line
	})
}

func treeConnectors(isLast bool) (branch, rail string) {
	if isLast {
		return "└─", "  "
	}
	return "├─", "│ "
}

func (pw prettyWriter) renderCategoryGroups(viols []model.Violation, isErr bool) bool {
	groups := groupViolationsByCategory(viols)
	collapsed := false
	for _, cat := range groups {
		fmt.Fprintf(pw.w, "%s %s\n", pw.p.bold(cat.name), pw.p.dim(fmt.Sprintf("(%d)", cat.total)))
		for i, rg := range cat.rules {
			if pw.ruleTree(rg, i == len(cat.rules)-1, isErr) {
				collapsed = true
			}
		}
		fmt.Fprintln(pw.w)
	}
	return collapsed
}

func (pw prettyWriter) ruleTree(rg ruleGroup, isLast, isErr bool) bool {
	branch, rail := treeConnectors(isLast)
	capHint := extractRuleCapHint(rg.rule, rg.items[0].Message)
	ruleLabel := pw.p.yellow(rg.rule)
	if isErr {
		ruleLabel = pw.p.boldRed("✗ " + rg.rule)
	}
	header := fmt.Sprintf("%s %s %s", pw.p.dim(branch), ruleLabel, pw.p.dim(fmt.Sprintf("(%d)", len(rg.items))))
	if capHint != "" {
		header += "  " + pw.p.dim(capHint)
	}
	fmt.Fprintln(pw.w, header)

	if !pw.showAll && !pw.showFixes && isFileGroupedRule(rg.rule) {
		return pw.fileGroupedItems(rg.items, rail, isErr)
	}
	if !pw.showFixes && isNumericMetricRule(rg.rule) {
		return pw.metricItems(rg, rail, isErr)
	}
	return pw.standardItems(rg.items, rail)
}

func isNumericMetricRule(rule string) bool {
	switch rule {
	case "func-complexity", "func-params", "file-import-weight", "file-loc", "cmd-loc":
		return true
	default:
		return false
	}
}

func isFileGroupedRule(rule string) bool {
	switch rule {
	case "test-name", "ts-any-leak", "silent-catch", "suppress-growth", "py-inline-import":
		return true
	default:
		return false
	}
}

func (pw prettyWriter) metricItems(rg ruleGroup, rail string, isErr bool) bool {
	shown, collapsed := slicePreview(rg.items, pw.showAll)
	valWidth, symWidth := measureMetricColumns(shown)
	for _, v := range shown {
		val := padLeft(formatMetricValue(v), valWidth)
		valStyled := colorMetricValue(pw.p, rg.rule, v.Head, isErr, val)
		loc := formatLocation(v)
		sym := extractSymbolName(v)
		if sym != "" {
			symCol := padRight(truncateRight(sym, symWidth), symWidth)
			locMax := pw.width - utf8.RuneCountInString(rail) - valWidth - symWidth - 6
			fmt.Fprintf(pw.w, "%s  %s  %s  %s\n", pw.p.dim(rail), valStyled, symCol, pw.p.dim(trimPrefixPath(loc, locMax)))
			continue
		}
		locMax := pw.width - utf8.RuneCountInString(rail) - valWidth - 4
		fmt.Fprintf(pw.w, "%s  %s  %s\n", pw.p.dim(rail), valStyled, pw.p.cyan(trimPrefixPath(loc, locMax)))
	}
	if collapsed {
		rest := rg.items[maxRulePreviewShown:]
		rangeHint := ""
		if minVal, maxVal := rest[len(rest)-1].Head, rest[0].Head; minVal > 0 && maxVal > 0 {
			rangeHint = fmt.Sprintf(" (%d..%d)", minVal, maxVal)
		}
		fmt.Fprintf(pw.w, "%s  %s\n", pw.p.dim(rail), pw.p.dim(fmt.Sprintf("… +%d more%s", len(rest), rangeHint)))
	}
	return collapsed
}

func measureMetricColumns(items []model.Violation) (valWidth, symWidth int) {
	valWidth = 4
	for _, v := range items {
		if l := utf8.RuneCountInString(formatMetricValue(v)); l > valWidth {
			valWidth = l
		}
		if l := utf8.RuneCountInString(extractSymbolName(v)); l > symWidth {
			symWidth = l
		}
	}
	if symWidth > 24 {
		symWidth = 24
	}
	return valWidth, symWidth
}

func buildFileBuckets(items []model.Violation) []fileBucket {
	byFile := make(map[string][]model.Violation)
	for _, v := range items {
		key := v.File
		if key == "" {
			key = v.Target
		}
		byFile[key] = append(byFile[key], v)
	}
	buckets := make([]fileBucket, 0, len(byFile))
	for file, list := range byFile {
		sort.Slice(list, func(i, j int) bool { return list[i].Line < list[j].Line })
		buckets = append(buckets, fileBucket{file: file, items: list})
	}
	sort.Slice(buckets, func(i, j int) bool {
		if len(buckets[i].items) != len(buckets[j].items) {
			return len(buckets[i].items) > len(buckets[j].items)
		}
		return buckets[i].file < buckets[j].file
	})
	return buckets
}

func (pw prettyWriter) fileGroupedItems(items []model.Violation, rail string, isErr bool) bool {
	buckets := buildFileBuckets(items)
	shown, collapsed := sliceFileBuckets(buckets)
	fileCol := measureBucketFileCol(shown, pw.width)
	for _, b := range shown {
		pw.writeFileBucket(b, rail, fileCol, isErr)
	}
	if collapsed {
		remFiles := len(buckets) - maxRulePreviewShown
		remItems := 0
		for _, b := range buckets[maxRulePreviewShown:] {
			remItems += len(b.items)
		}
		fmt.Fprintf(pw.w, "%s  %s\n", pw.p.dim(rail), pw.p.dim(fmt.Sprintf("… +%d more across %d files", remItems, remFiles)))
	}
	return collapsed
}

func measureBucketFileCol(buckets []fileBucket, width int) int {
	col := 0
	for _, b := range buckets {
		label := b.file
		if len(b.items) == 1 && b.items[0].Line > 0 {
			label = fmt.Sprintf("%s:%d", b.file, b.items[0].Line)
		}
		if l := utf8.RuneCountInString(label); l > col {
			col = l
		}
	}
	if maxCol := width/2 - 2; col > maxCol {
		col = maxCol
	}
	return col
}

func (pw prettyWriter) writeFileBucket(b fileBucket, rail string, fileCol int, isErr bool) {
	railLen := utf8.RuneCountInString(rail)
	if len(b.items) > 1 {
		fileText := padRight(trimPrefixPath(b.file, fileCol), fileCol)
		countText := fmt.Sprintf("×%d", len(b.items))
		countStyled := pw.p.yellow(countText)
		if isErr {
			countStyled = pw.p.boldRed(countText)
		}
		linesText := compactLineList(b.items)
		avail := pw.width - railLen - fileCol - utf8.RuneCountInString(countText) - 6
		fmt.Fprintf(pw.w, "%s  %s  %s  %s\n",
			pw.p.dim(rail), pw.p.cyan(fileText), countStyled, pw.p.dim(truncateRight(linesText, avail)))
		return
	}
	v := b.items[0]
	loc := padRight(trimPrefixPath(formatLocation(v), fileCol), fileCol)
	avail := pw.width - railLen - fileCol - 4
	fmt.Fprintf(pw.w, "%s  %s  %s\n", pw.p.dim(rail), pw.p.cyan(loc), pw.p.dim(truncateRight(compactSingleDetail(v), avail)))
}

func (pw prettyWriter) standardItems(items []model.Violation, rail string) bool {
	shown, collapsed := slicePreview(items, pw.showAll)
	avail := pw.width - utf8.RuneCountInString(rail) - 2
	for _, v := range shown {
		pw.writeStandardItem(v, rail, avail, pw.showFixes)
	}
	if collapsed {
		fmt.Fprintf(pw.w, "%s  %s\n", pw.p.dim(rail), pw.p.dim(fmt.Sprintf("… +%d more", len(items)-maxRulePreviewShown)))
	}
	return collapsed
}

func (pw prettyWriter) writeStandardItem(v model.Violation, rail string, avail int, showFix bool) {
	loc := formatLocation(v)
	detail := compactSingleDetail(v)
	if detail == "" {
		fmt.Fprintf(pw.w, "%s  %s\n", pw.p.dim(rail), pw.p.cyan(trimPrefixPath(loc, avail)))
	} else if utf8.RuneCountInString(loc)+2+utf8.RuneCountInString(detail) <= avail {
		fmt.Fprintf(pw.w, "%s  %s  %s\n", pw.p.dim(rail), pw.p.cyan(loc), detail)
	} else {
		fmt.Fprintf(pw.w, "%s  %s\n", pw.p.dim(rail), pw.p.cyan(trimPrefixPath(loc, avail)))
		for _, line := range wrapText(detail, avail-2) {
			fmt.Fprintf(pw.w, "%s    %s\n", pw.p.dim(rail), line)
		}
	}
	if showFix && v.Fix != "" {
		pw.writeFixLines(rail, avail, v.Fix)
	}
}

func (pw prettyWriter) writeFixLines(rail string, avail int, fix string) {
	for idx, line := range wrapText(fix, avail-6) {
		if idx == 0 {
			fmt.Fprintf(pw.w, "%s    %s\n", pw.p.dim(rail), pw.p.dim("└─ "+line))
			continue
		}
		fmt.Fprintf(pw.w, "%s       %s\n", pw.p.dim(rail), pw.p.dim(line))
	}
}

func slicePreview(items []model.Violation, showAll bool) ([]model.Violation, bool) {
	if !showAll && len(items) > defaultRulePreviewLimit {
		return items[:maxRulePreviewShown], true
	}
	return items, false
}

func sliceFileBuckets(buckets []fileBucket) ([]fileBucket, bool) {
	if len(buckets) > defaultRulePreviewLimit {
		return buckets[:maxRulePreviewShown], true
	}
	return buckets, false
}
