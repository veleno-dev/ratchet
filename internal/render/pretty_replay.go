package render

import (
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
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
	badge := "PASS"
	if res.BloatAlert || res.AlertCheckpoints > 0 {
		badge = "ALERT"
	}
	writeBanner(w, p, "ratchet replay · "+label, badge, width)
	fmt.Fprintln(w)
	if res.Check == "window" {
		renderReplayWindowTable(w, p, res.Points, width)
	} else {
		renderReplayTrendTable(w, p, res.Points, width)
	}
	renderReplaySummary(w, p, res, width)
	return nil
}

func renderReplayWindowTable(w io.Writer, p palette, points []ReplayPoint, width int) {
	header := fmt.Sprintf("%s %s %s %s %s %s %s %s",
		padRight("#", 3), padRight("Date", 10), padRight("SHA", 7),
		padLeft("LOC", 7), padLeft("Add/Del (Del%)", 17),
		padLeft("Vel", 5), padRight("State", 5), "Alerts",
	)
	fmt.Fprintln(w, p.bold(header))
	fmt.Fprintln(w, p.dim(strings.Repeat("─", width)))
	for i, pt := range points {
		addDel, vel, _, _ := formatReplayMetrics(i, pt, "—")
		alerts := truncateRight(formatRuleCounts(pt.AlertRules), max(12, width-62))
		fmt.Fprintf(w, "%s %s %s %s %s %s %s %s\n",
			padRight(strconv.Itoa(pt.Index), 3),
			padRight(pt.Date, 10),
			p.dim(padRight(truncateRight(pt.SHA, 7), 7)),
			padLeft(formatInt(pt.ProdLOC), 7),
			colorReplayAddDel(p, pt, padLeft(addDel, 17)),
			padLeft(vel, 5),
			colorReplayStatus(p, pt.Status, padRight(pt.Status, 5)),
			p.dim(alerts),
		)
	}
}

func renderReplayTrendTable(w io.Writer, p palette, points []ReplayPoint, width int) {
	header := fmt.Sprintf("%s %s %s %s %s %s %s %s %s %s",
		padRight("#", 3), padRight("Date", 10), padRight("SHA", 7),
		padLeft("LOC", 7), padLeft("Dirs", 4), padLeft("Add/Del (Del%)", 17),
		padLeft("Vel", 5), padLeft("Acc", 6), padLeft("Big", 3), padLeft("God", 3),
	)
	fmt.Fprintln(w, p.bold(header))
	fmt.Fprintln(w, p.dim(strings.Repeat("─", width)))
	for i, pt := range points {
		addDel, vel, _, acc := formatReplayMetrics(i, pt, "—")
		fmt.Fprintf(w, "%s %s %s %s %s %s %s %s %s %s\n",
			padRight(strconv.Itoa(pt.Index), 3),
			padRight(pt.Date, 10),
			p.dim(padRight(truncateRight(pt.SHA, 7), 7)),
			padLeft(formatInt(pt.ProdLOC), 7),
			padLeft(formatInt(pt.Dirs), 4),
			colorReplayAddDel(p, pt, padLeft(addDel, 17)),
			padLeft(vel, 5), padLeft(acc, 6),
			padLeft(strconv.Itoa(pt.BigFiles), 3),
			padLeft(strconv.Itoa(pt.GodTypes), 3),
		)
	}
}

func renderReplaySummary(w io.Writer, p palette, res ReplayResult, width int) {
	fmt.Fprintf(w, "\n%s\n", p.dim(strings.Repeat("─", width)))
	status := p.boldGreen("PASS")
	if res.BloatAlert || res.AlertCheckpoints > 0 {
		status = p.boldRed("ALERT")
	}
	fmt.Fprintf(w, "%s  %s / %s prod LOC (%s deletion)\n",
		status,
		colorAdded(p, res.TotalAdded),
		colorDeleted(p, res.TotalDeleted),
		colorDelPct(p, res.TotalDelPct),
	)
	fmt.Fprintf(w, "%s\n", p.dim(fmt.Sprintf("trend  peak_vel %.1f · peak_accel %+.1f · end_vel %.1f · end_ma_del %.1f%%",
		res.PeakVel, res.PeakAccel, res.EndVel, res.EndMADelPct)))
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

func colorReplayAddDel(p palette, pt ReplayPoint, padded string) string {
	if pt.Added == 0 && pt.Deleted == 0 {
		return p.dim(padded)
	}
	if pt.DelPct >= 30 {
		return p.green(padded)
	}
	if pt.DelPct >= 15 {
		return p.yellow(padded)
	}
	return p.red(padded)
}

func colorReplayStatus(p palette, status, padded string) string {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "PASS", "OK":
		return p.green(padded)
	case "FAIL", "ALERT":
		return p.boldRed(padded)
	case "WARN":
		return p.yellow(padded)
	default:
		return p.dim(padded)
	}
}
