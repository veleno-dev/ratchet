package render

import (
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

const wowDigits = "123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"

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
		renderReplayWindowSummary(w, p, res, width)
		return nil
	}
	renderReplayHeatmap(w, p, res.Points, width)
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

type dirRow struct {
	dir   string
	start int
	end   int
	net   int
}

func collectReplayDirs(points []ReplayPoint) ([]dirRow, int) {
	if len(points) == 0 {
		return nil, 0
	}
	first := points[0]
	last := points[len(points)-1]
	seen := make(map[string]bool)
	maxMag := 0
	for i, pt := range points {
		for d := range pt.DirLOC {
			seen[d] = true
		}
		if i == 0 {
			continue
		}
		for d, pair := range pt.DirDelta {
			seen[d] = true
			if mag := cellMagnitude(pair); mag > maxMag {
				maxMag = mag
			}
		}
	}
	rows := make([]dirRow, 0, len(seen))
	for d := range seen {
		s := first.DirLOC[d]
		e := last.DirLOC[d]
		rows = append(rows, dirRow{dir: d, start: s, end: e, net: e - s})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].end != rows[j].end {
			return rows[i].end > rows[j].end
		}
		return rows[i].dir < rows[j].dir
	})
	return rows, maxMag
}

func cellMagnitude(pair [2]int) int {
	added, deleted := pair[0], pair[1]
	if added == 0 && deleted == 0 {
		return 0
	}
	net := added - deleted
	if net < 0 {
		return -net
	}
	if net > 0 {
		return net
	}
	return added
}

func renderHeatCell(p palette, pair [2]int, maxMag int) string {
	mag := cellMagnitude(pair)
	if mag == 0 || maxMag <= 0 {
		return " "
	}
	idx := 0
	if maxMag > 1 {
		idx = int(math.Round(float64(mag-1) * float64(len(wowDigits)-1) / float64(maxMag-1)))
		idx = max(0, min(len(wowDigits)-1, idx))
	}
	ch := wowDigits[idx : idx+1]
	tier := (idx * 4) / len(wowDigits)
	net := pair[0] - pair[1]
	switch {
	case net > 0:
		return p.wrap(heatGrowCode(tier), ch)
	case net < 0:
		return p.wrap(heatShrinkCode(tier), ch)
	default:
		if tier >= 2 {
			return p.wrap("1;38;5;51", ch)
		}
		return p.wrap("38;5;81", ch)
	}
}

func heatGrowCode(tier int) string {
	switch tier {
	case 0:
		return "38;5;221"
	case 1:
		return "38;5;214"
	case 2:
		return "38;5;203"
	default:
		return "1;38;5;196"
	}
}

func heatShrinkCode(tier int) string {
	switch tier {
	case 0:
		return "38;5;114"
	case 1:
		return "38;5;77"
	case 2:
		return "38;5;41"
	default:
		return "1;38;5;46"
	}
}

type heatmapMatrix struct {
	points []ReplayPoint
	rows   []dirRow
	maxMag int
	pkgW   int
	width  int
}

func renderReplayHeatmap(w io.Writer, p palette, points []ReplayPoint, width int) {
	rows, maxMag := collectReplayDirs(points)
	if len(points) == 0 {
		fmt.Fprintln(w, p.dim("no commits in replay"))
		return
	}
	m := heatmapMatrix{
		points: points,
		rows:   rows,
		maxMag: maxMag,
		pkgW:   measureDirColumn(rows),
		width:  width,
	}
	steps := len(points) - 1
	availCols := width - m.pkgW - 25
	if steps > 0 && steps > availCols {
		renderReplayVerticalMatrix(w, p, m)
		return
	}
	renderReplayHorizontalMatrix(w, p, m)
}

func measureDirColumn(rows []dirRow) int {
	w := len("Package")
	for _, r := range rows {
		w = max(w, utf8.RuneCountInString(r.dir))
	}
	return min(w, 24)
}

func renderReplayHorizontalMatrix(w io.Writer, p palette, m heatmapMatrix) {
	steps := len(m.points) - 1
	pitch := 1
	if steps > 0 && steps*2 <= m.width-m.pkgW-25 {
		pitch = 2
	}
	ruler := buildCommitRuler(m.points, pitch)
	fmt.Fprintf(w, "%s %s %s %s  %s\n",
		p.bold(padRight("Package", m.pkgW)), p.bold(padLeft("Start", 6)),
		p.bold(padLeft("End", 6)), p.bold(padLeft("Net", 7)), p.dim(ruler))
	fmt.Fprintln(w, p.dim(strings.Repeat("─", m.width)))

	for _, r := range m.rows {
		var cells strings.Builder
		for i := 1; i < len(m.points); i++ {
			cells.WriteString(renderHeatCell(p, m.points[i].DirDelta[r.dir], m.maxMag))
			if pitch == 2 && i < len(m.points)-1 {
				cells.WriteByte(' ')
			}
		}
		fmt.Fprintf(w, "%s %s %s %s  %s\n",
			padRight(truncateRight(r.dir, m.pkgW), m.pkgW),
			p.dim(padLeft(formatInt(r.start), 6)),
			padLeft(formatInt(r.end), 6),
			colorReplayNet(p, 1, r.net, 7),
			cells.String(),
		)
	}
	renderHeatmapFooter(w, p, m)
}

func buildCommitRuler(points []ReplayPoint, pitch int) string {
	if len(points) < 2 {
		return ""
	}
	left := strconv.Itoa(points[1].Index)
	right := strconv.Itoa(points[len(points)-1].Index)
	span := (len(points)-1)*pitch - (pitch - 1)
	if len(points) == 2 || span <= len(left)+len(right) {
		return left + "→" + right
	}
	return left + strings.Repeat(" ", span-len(left)-len(right)) + right
}

func renderReplayVerticalMatrix(w io.Writer, p palette, m heatmapMatrix) {
	maxCols := min(len(m.rows), min(len(wowDigits), max(8, m.width-42)))
	shown := m.rows[:maxCols]
	var legend []string
	var colKeys strings.Builder
	for i, r := range shown {
		k := wowDigits[i : i+1]
		colKeys.WriteString(k)
		legend = append(legend, k+":"+r.dir)
	}
	for _, line := range wrapText(strings.Join(legend, "  "), m.width) {
		fmt.Fprintln(w, p.dim(line))
	}
	fmt.Fprintln(w)
	colHdr, labels, rangeW := replayRangeLabels(m.points)
	fmt.Fprintf(w, "%s %s  %s  %s %s %s\n",
		p.bold(padRight(colHdr, rangeW)), p.bold(padRight("Date", 10)),
		p.bold(colKeys.String()), p.bold(padLeft("LOC", 7)), p.bold(padLeft("Net", 7)), p.bold(padLeft("Err", 3)))
	fmt.Fprintln(w, p.dim(strings.Repeat("─", m.width)))
	for i, pt := range m.points {
		var cells strings.Builder
		for _, r := range shown {
			if i == 0 {
				cells.WriteByte(' ')
			} else {
				cells.WriteString(renderHeatCell(p, pt.DirDelta[r.dir], m.maxMag))
			}
		}
		fmt.Fprintf(w, "%s %s  %s  %s %s %s\n",
			padRight(labels[i], rangeW), p.dim(padRight(pt.Date, 10)),
			cells.String(), padLeft(formatInt(pt.ProdLOC), 7),
			colorReplayNet(p, i, pt.NetLOC, 7), colorErrorCount(p, pt.Errors, 3))
	}
	renderHeatmapFooter(w, p, m)
}

func renderHeatmapFooter(w io.Writer, p palette, m heatmapMatrix) {
	first := m.points[0]
	last := m.points[len(m.points)-1]
	net := last.ProdLOC - first.ProdLOC
	fmt.Fprintln(w, p.dim(strings.Repeat("─", m.width)))
	errText := fmt.Sprintf("%d → %d", first.Errors, last.Errors)
	if last.Errors > 0 {
		errText = p.boldRed(errText)
	} else {
		errText = p.green(errText)
	}
	fmt.Fprintf(w, "Total  %s → %s prod LOC (%s net)  ·  errors %s\n",
		formatInt(first.ProdLOC), formatInt(last.ProdLOC), colorSignedDelta(p, net), errText)
	if m.maxMag > 0 {
		fmt.Fprintf(w, "%s\n", p.dim(fmt.Sprintf("scale 1..Z (Z = %s LOC)  ·  amber→red +  ·  green -  ·  cyan rewrite", formatInt(m.maxMag))))
	}
}

func colorErrorCount(p palette, count, width int) string {
	text := padLeft(strconv.Itoa(count), width)
	if count > 0 {
		return p.red(text)
	}
	return p.green(text)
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
		padLeft("Net", 7), padLeft("Err", 3), padRight("State", 5), "Alerts",
	)
	fmt.Fprintln(w, p.bold(header))
	fmt.Fprintln(w, p.dim(strings.Repeat("─", width)))
	alertW := max(14, width-rangeW-44)
	for i, pt := range points {
		alerts := truncateRight(formatRuleCounts(pt.AlertRules), alertW)
		fmt.Fprintf(w, "%s  %s  %s  %s  %s  %s  %s\n",
			padRight(labels[i], rangeW), p.dim(padRight(pt.Date, 10)),
			padLeft(formatInt(pt.ProdLOC), 7), colorReplayNet(p, i, pt.NetLOC, 7),
			colorErrorCount(p, pt.Errors, 3), colorReplayStatus(p, pt.Status, padRight(pt.Status, 5)),
			p.dim(alerts),
		)
	}
}

func renderReplayWindowSummary(w io.Writer, p palette, res ReplayResult, width int) {
	fmt.Fprintf(w, "\n%s\n", p.dim(strings.Repeat("─", width)))
	fmt.Fprintf(w, "alerts  %d/%d checkpoints", res.AlertCheckpoints, len(res.Points))
	if len(res.WindowRuleCounts) > 0 {
		fmt.Fprintf(w, "  ·  %s", formatRuleSummary(res.WindowRuleCounts))
	}
	fmt.Fprintln(w)
	if res.FirstAlert != nil {
		fmt.Fprintf(w, "%s\n", p.dim(fmt.Sprintf("first  #%d %s %s (%s)",
			res.FirstAlert.Index, res.FirstAlert.Date, res.FirstAlert.SHA, formatRuleCounts(res.FirstAlert.Rules))))
	}
	if res.BloatAlert && res.AlertReason != "" {
		for _, line := range wrapText(res.AlertReason, width) {
			fmt.Fprintln(w, p.red(line))
		}
	}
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
