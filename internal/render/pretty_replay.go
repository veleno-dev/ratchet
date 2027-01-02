package render

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"
)

func renderReplayPretty(w io.Writer, res ReplayResult, color bool) error {
	p := palette{color: color}
	label := res.Repo
	if label == "" {
		label = res.Ref
	}
	if label == "" {
		label = "."
	}
	fmt.Fprintf(w, "%s\n\n", p.boldCyan("Replay  "+label))
	if res.Check == "window" {
		renderReplayWindowTable(w, p, res.Points)
	} else {
		renderReplayTrendTable(w, p, res.Points)
	}
	renderReplaySummary(w, p, res)
	return nil
}

func renderReplayWindowTable(w io.Writer, p palette, points []ReplayPoint) {
	header := fmt.Sprintf("%s  %s  %s  %s  %s  %s  %s  %s  %s  %s  %s  %s  %s",
		padRight("#", 3), padRight("Date", 10), padRight("SHA", 8),
		padLeft("ProdLOC", 7), padLeft("Dirs", 4), padLeft("Add/Del (Del%)", 17),
		padLeft("Vel/C", 6), padLeft("MA", 6), padLeft("Acc", 6),
		padRight("Status", 6), padRight("Base", 8), padLeft("Win", 3), "Alerts",
	)
	fmt.Fprintln(w, p.bold(header))
	fmt.Fprintln(w, p.dim(strings.Repeat("─", utf8.RuneCountInString(header))))
	for i, pt := range points {
		addDel, vel, ma, acc := formatReplayMetrics(i, pt)
		base := pt.BaseSHA
		if base == "" {
			base = "—"
		}
		fmt.Fprintf(w, "%s  %s  %s  %s  %s  %s  %s  %s  %s  %s  %s  %s  %s\n",
			padRight(strconv.Itoa(pt.Index), 3),
			padRight(pt.Date, 10),
			p.dim(padRight(pt.SHA, 8)),
			padLeft(formatInt(pt.ProdLOC), 7),
			padLeft(formatInt(pt.Dirs), 4),
			colorReplayAddDel(p, pt, padLeft(addDel, 17)),
			padLeft(vel, 6), padLeft(ma, 6), padLeft(acc, 6),
			colorReplayStatus(p, pt.Status, padRight(pt.Status, 6)),
			p.dim(padRight(base, 8)),
			padLeft(strconv.Itoa(pt.WinCommits), 3),
			formatRuleCounts(pt.AlertRules),
		)
	}
}

func renderReplayTrendTable(w io.Writer, p palette, points []ReplayPoint) {
	header := fmt.Sprintf("%s  %s  %s  %s  %s  %s  %s  %s  %s  %s  %s  %s  %s  %s  %s",
		padRight("#", 3), padRight("Date", 10), padRight("SHA", 8),
		padLeft("ProdLOC", 7), padLeft("Dirs", 4), padLeft("Add/Del (Del%)", 17),
		padLeft("Vel/C", 6), padLeft("MA", 6), padLeft("Acc", 6),
		padLeft("MaxCmd", 6), padLeft("BigF", 4), padLeft("God", 3),
		padLeft("TOnl", 4), padLeft("Para", 4), padLeft("Unwr", 4),
	)
	fmt.Fprintln(w, p.bold(header))
	fmt.Fprintln(w, p.dim(strings.Repeat("─", utf8.RuneCountInString(header))))
	for i, pt := range points {
		addDel, vel, ma, acc := formatReplayMetrics(i, pt)
		fmt.Fprintf(w, "%s  %s  %s  %s  %s  %s  %s  %s  %s  %s  %s  %s  %s  %s  %s\n",
			padRight(strconv.Itoa(pt.Index), 3),
			padRight(pt.Date, 10),
			p.dim(padRight(pt.SHA, 8)),
			padLeft(formatInt(pt.ProdLOC), 7),
			padLeft(formatInt(pt.Dirs), 4),
			colorReplayAddDel(p, pt, padLeft(addDel, 17)),
			padLeft(vel, 6), padLeft(ma, 6), padLeft(acc, 6),
			padLeft(formatInt(pt.MaxCmdLOC), 6),
			padLeft(strconv.Itoa(pt.BigFiles), 4),
			padLeft(strconv.Itoa(pt.GodTypes), 3),
			padLeft(strconv.Itoa(pt.TestOnly), 4),
			padLeft(strconv.Itoa(pt.Parallels), 4),
			padLeft(strconv.Itoa(pt.Unwired), 4),
		)
	}
}

func renderReplaySummary(w io.Writer, p palette, res ReplayResult) {
	fmt.Fprintf(w, "\n%s\n", p.bold("Summary:"))
	status := p.boldGreen("PASS")
	if res.BloatAlert || res.AlertCheckpoints > 0 {
		status = p.boldRed("ALERT")
	}
	fmt.Fprintf(w, "  Status: %s\n", status)
	fmt.Fprintf(w, "  Total:  %s / %s prod LOC (%s deletion)\n",
		colorAdded(p, res.TotalAdded),
		colorDeleted(p, res.TotalDeleted),
		colorDelPct(p, res.TotalDelPct),
	)
	fmt.Fprintf(w, "  Trend:  peak_vel=%.1f · peak_accel=%+.1f · end_vel=%.1f · end_ma_del=%.1f%%\n",
		res.PeakVel, res.PeakAccel, res.EndVel, res.EndMADelPct,
	)
	if res.Check == "window" {
		fmt.Fprintf(w, "  Alerts: %d/%d checkpoints alerted\n", res.AlertCheckpoints, len(res.Points))
		if len(res.WindowRuleCounts) > 0 {
			fmt.Fprintf(w, "  Rules:  %s\n", formatRuleSummary(res.WindowRuleCounts))
		}
		if res.FirstAlert != nil {
			fmt.Fprintf(w, "  First:  #%d %s %s (%s)\n",
				res.FirstAlert.Index, res.FirstAlert.Date, res.FirstAlert.SHA, formatRuleCounts(res.FirstAlert.Rules))
		}
	}
	if res.BloatAlert && res.AlertReason != "" {
		fmt.Fprintf(w, "  Reason: %s\n", p.red(res.AlertReason))
	}
}

func formatReplayMetrics(index int, pt ReplayPoint) (addDel, vel, ma, acc string) {
	addDel = "—"
	if pt.Added > 0 || pt.Deleted > 0 {
		addDel = fmt.Sprintf("+%d/-%d (%d%%)", pt.Added, pt.Deleted, pt.DelPct)
	}
	vel = "—"
	ma = "—"
	acc = "—"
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
