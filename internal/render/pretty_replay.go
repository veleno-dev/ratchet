package render

import (
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

func renderReplayPretty(w io.Writer, res ReplayResult, color bool) error {
	p := palette{color: color}
	width := termWidth(w)
	label := res.Repo
	if label == "" {
		label = res.Ref
	}
	if label == "" {
		label = "."
	}
	writeBanner(w, p, "ratchet replay · "+label, replayBadge(res), width)
	fmt.Fprintln(w)
	if res.Check == "window" {
		renderReplayWindowTable(w, p, res.Points, width)
	} else {
		renderReplayHealthTable(w, p, res.Points, width)
	}
	renderReplaySummary(w, p, res, width)
	return nil
}

func replayBadge(res ReplayResult) string {
	if res.Check == "window" {
		if res.BloatAlert || res.AlertCheckpoints > 0 {
			return "ALERT"
		}
		return "PASS"
	}
	if len(res.Points) == 0 {
		return "PASS"
	}
	endErr := res.Points[len(res.Points)-1].Errors
	if endErr == 0 {
		return "PASS"
	}
	return fmt.Sprintf("FAIL · %d %s", endErr, pluralWord(endErr, "error", "errors"))
}

func replayRangeLabels(points []ReplayPoint) (header string, labels []string, colW int) {
	labels = make([]string, len(points))
	multi := false
	for i, pt := range points {
		if i > 0 && pt.Index-points[i-1].Index > 1 {
			multi = true
			labels[i] = fmt.Sprintf("%d→%d (%dc)", points[i-1].Index, pt.Index, pt.Index-points[i-1].Index)
		} else {
			labels[i] = strconv.Itoa(pt.Index)
		}
	}
	header = "#"
	if multi {
		header = "Range"
	}
	colW = utf8.RuneCountInString(header)
	for _, s := range labels {
		colW = max(colW, utf8.RuneCountInString(s))
	}
	return header, labels, max(colW, 3)
}

func renderReplayWindowTable(w io.Writer, p palette, points []ReplayPoint, width int) {
	colHdr, labels, rangeW := replayRangeLabels(points)
	header := fmt.Sprintf("%s  %s  %s  %s  %s  %s  %s",
		padRight(colHdr, rangeW), padRight("Date", 10), padLeft("LOC", 7),
		padLeft("Net", 7), padLeft("Err", 4), padRight("State", 5), "Alerts",
	)
	fmt.Fprintln(w, p.bold(header))
	fmt.Fprintln(w, p.dim(strings.Repeat("─", width)))
	alertW := max(14, width-rangeW-45)
	for i, pt := range points {
		prevErr := pt.Errors
		if i > 0 {
			prevErr = points[i-1].Errors
		}
		alerts := truncateRight(formatRuleCounts(pt.AlertRules), alertW)
		fmt.Fprintf(w, "%s  %s  %s  %s  %s  %s  %s\n",
			padRight(labels[i], rangeW),
			p.dim(padRight(pt.Date, 10)),
			padLeft(formatInt(pt.ProdLOC), 7),
			colorReplayNet(p, i, pt.NetLOC, 7),
			colorTrendDelta(p, i, pt.Errors, prevErr, 4),
			colorReplayStatus(p, pt.Status, padRight(pt.Status, 5)),
			p.dim(alerts),
		)
	}
}

func renderReplayHealthTable(w io.Writer, p palette, points []ReplayPoint, width int) {
	colHdr, labels, rangeW := replayRangeLabels(points)
	header := fmt.Sprintf("%s %s %s %s %s %s %s  %s",
		padRight(colHdr, rangeW), padRight("Date", 10), padLeft("LOC", 7),
		padLeft("Net", 7), padLeft("Err", 3), padLeft("p95", 3), padLeft("Cog", 3), "Where",
	)
	fmt.Fprintln(w, p.bold(header))
	fmt.Fprintln(w, p.dim(strings.Repeat("─", width)))
	whereW := max(18, width-rangeW-41)
	for i, pt := range points {
		prevErr, prevCog := pt.Errors, pt.MaxCog
		if i > 0 {
			prevErr = points[i-1].Errors
			prevCog = points[i-1].MaxCog
		}
		where := truncateRight(formatReplayWhere(i, pt), whereW)
		fmt.Fprintf(w, "%s %s %s %s %s %s %s  %s\n",
			padRight(labels[i], rangeW),
			p.dim(padRight(pt.Date, 10)),
			padLeft(formatInt(pt.ProdLOC), 7),
			colorReplayNet(p, i, pt.NetLOC, 7),
			colorTrendDelta(p, i, pt.Errors, prevErr, 3),
			p.dim(padLeft(strconv.Itoa(pt.FuncP95), 3)),
			colorTrendDelta(p, i, pt.MaxCog, prevCog, 3),
			p.dim(where),
		)
	}
}

func formatReplayWhere(index int, pt ReplayPoint) string {
	if index == 0 {
		return fmt.Sprintf("%d %s (initial)", pt.Dirs, pluralWord(pt.Dirs, "dir", "dirs"))
	}
	if pt.ChangedFiles == 0 && pt.Added == 0 && pt.Deleted == 0 {
		return "no prod changes"
	}
	if pt.TopDir == "" {
		return fmt.Sprintf("in-place (+%d/-%d)", pt.Added, pt.Deleted)
	}
	if pt.ChangedDirs <= 1 {
		return fmt.Sprintf("%s (%df)", pt.TopDir, pt.ChangedFiles)
	}
	return fmt.Sprintf("%s (%d%%, %df)", pt.TopDir, pt.TopDirPct, pt.ChangedFiles)
}

func colorReplayNet(p palette, index, net, width int) string {
	if index == 0 {
		return p.dim(padLeft("—", width))
	}
	if net == 0 {
		return p.dim(padLeft("0", width))
	}
	if net < 0 {
		return p.green(padLeft(formatInt(net), width))
	}
	text := padLeft("+"+formatInt(net), width)
	if net >= 500 {
		return p.red(text)
	}
	return p.yellow(text)
}

func colorTrendDelta(p palette, index, cur, prev, width int) string {
	text := padLeft(strconv.Itoa(cur), width)
	if index == 0 || cur == prev {
		return p.dim(text)
	}
	if cur > prev {
		return p.red(text)
	}
	return p.green(text)
}

func renderReplaySummary(w io.Writer, p palette, res ReplayResult, width int) {
	fmt.Fprintf(w, "\n%s\n", p.dim(strings.Repeat("─", width)))
	if len(res.Points) > 0 {
		first := res.Points[0]
		last := res.Points[len(res.Points)-1]
		net := last.ProdLOC - first.ProdLOC
		fmt.Fprintf(w, "%s → %s prod LOC (%s net)  ·  errors %d → %d  ·  p95 %d → %d  ·  max cog %d → %d\n",
			formatInt(first.ProdLOC), formatInt(last.ProdLOC), colorSignedDelta(p, net),
			first.Errors, last.Errors, first.FuncP95, last.FuncP95, first.MaxCog, last.MaxCog)
	}
	if res.Check == "window" {
		fmt.Fprintf(w, "alerts  %d/%d checkpoints", res.AlertCheckpoints, len(res.Points))
		if len(res.WindowRuleCounts) > 0 {
			fmt.Fprintf(w, "  ·  %s", formatRuleSummary(res.WindowRuleCounts))
		}
		fmt.Fprintln(w)
		if res.FirstAlert != nil {
			fmt.Fprintf(w, "%s\n", p.dim(fmt.Sprintf("first  #%d %s %s (%s)",
				res.FirstAlert.Index, res.FirstAlert.Date, res.FirstAlert.SHA, formatRuleCounts(res.FirstAlert.Rules))))
		}
	}
	if res.BloatAlert && res.AlertReason != "" {
		for _, line := range wrapText(res.AlertReason, width) {
			fmt.Fprintln(w, p.red(line))
		}
	}
}

func formatRuleSummary(counts map[string]int) string {
	type pair struct {
		rule  string
		count int
	}
	items := make([]pair, 0, len(counts))
	for r, c := range counts {
		items = append(items, pair{rule: r, count: c})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].count != items[j].count {
			return items[i].count > items[j].count
		}
		return items[i].rule < items[j].rule
	})
	parts := make([]string, 0, len(items))
	for _, it := range items {
		parts = append(parts, fmt.Sprintf("%s ×%d", it.rule, it.count))
	}
	return strings.Join(parts, " · ")
}

func formatReplayMetrics(index int, pt ReplayPoint, dash string) (addDel, vel, ma, acc string) {
	addDel = dash
	if pt.Added > 0 || pt.Deleted > 0 {
		addDel = fmt.Sprintf("+%d/-%d (%d%%)", pt.Added, pt.Deleted, pt.DelPct)
	}
	vel = dash
	ma = dash
	acc = dash
	if index > 0 {
		vel = fmt.Sprintf("%.1f", pt.VelPerCommit)
		ma = fmt.Sprintf("%.1f", pt.MAVel)
	}
	if index >= 2 {
		acc = fmt.Sprintf("%+.1f", pt.Accel)
	}
	return addDel, vel, ma, acc
}

func colorReplayStatus(p palette, status, padded string) string {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "PASS", "OK":
		return p.green(padded)
	case "FAIL", "ALERT":
		return p.boldRed(padded)
	default:
		return p.dim(padded)
	}
}
