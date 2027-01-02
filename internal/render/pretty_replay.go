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

const (
	wowGrowDigits   = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	wowShrinkDigits = "abcdefghijklmnopqrstuvwxyz"
	wowHeader       = "0 1 2 3 4 5 6 7 8 9 a b c d e f g h i j k l m n o p q r s t u v w x y z"
	wowStripWidth   = wowChannelCount*2 - 1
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
	writeBanner(w, p, "ratchet waterfall · "+label, replayBadge(res), width)
	fmt.Fprintln(w)
	if res.Check == "window" {
		renderReplayWindowTable(w, p, res.Points, width)
		renderReplayWindowSummary(w, p, res, width)
		return nil
	}
	renderWowChannelPrintout(w, p, res, width)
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
	return fmt.Sprintf("FAIL · %s %s", formatInt(endErr), pluralWord(endErr, "error", "errors"))
}

type wowColWidths struct {
	rangeW int
	filesW int
	locW   int
	netW   int
	errW   int
}

func computeWowColWidths(points []ReplayPoint, rangeW int) wowColWidths {
	cols := wowColWidths{rangeW: rangeW, filesW: 5, locW: 6, netW: 7, errW: 3}
	for i, pt := range points {
		cols.filesW = max(cols.filesW, len(formatInt(livingFileCount(pt))))
		cols.locW = max(cols.locW, len(formatInt(pt.ProdLOC)))
		cols.errW = max(cols.errW, len(formatInt(pt.Errors)))
		if i > 0 {
			netLen := len(formatInt(pt.NetLOC))
			if pt.NetLOC > 0 {
				netLen++
			}
			cols.netW = max(cols.netW, netLen)
		}
	}
	return cols
}

func (c wowColWidths) lineWidth() int {
	return wowStripWidth + 2 + c.rangeW + 1 + 10 + 1 + c.filesW + 1 + c.locW + 1 + c.netW + 1 + c.errW
}

func renderWowChannelPrintout(w io.Writer, p palette, res ReplayResult, width int) {
	if len(res.Points) == 0 {
		fmt.Fprintln(w, p.dim("no commits in waterfall"))
		return
	}
	grid := buildChannelGrid(res)
	colHdr, labels, rangeW := replayRangeLabels(res.Points)
	cols := computeWowColWidths(res.Points, rangeW)
	sepW := grid.renderHeader(w, p, colHdr, cols, width)
	for i, pt := range res.Points {
		strip := formatChannelStrip(p, grid.rows[i], grid.occupied[i], grid.scaleCap)
		fmt.Fprintf(w, "%s  %s %s %s %s %s %s\n",
			strip,
			padRight(labels[i], cols.rangeW), p.dim(padRight(pt.Date, 10)),
			p.dim(padLeft(formatInt(livingFileCount(pt)), cols.filesW)),
			padLeft(formatInt(pt.ProdLOC), cols.locW), colorReplayNet(p, i, pt, cols.netW),
			colorErrorCount(p, pt.Errors, cols.errW))
	}
	renderWowFooter(w, p, res.Points, grid, sepW)
	if grid.zoomed {
		renderZoomedFiles(w, p, grid.zoomedList)
	}
}

func (g channelGrid) renderHeader(w io.Writer, p palette, colHdr string, cols wowColWidths, width int) int {
	title := "CHANNELS 0..z (tree order)"
	if g.zoomed {
		title = fmt.Sprintf("CHANNELS %s..%s → 36 SUB-CHANNELS (0..z)", channelLabel(g.zoomRange[0]), channelLabel(g.zoomRange[1]))
	}
	fmt.Fprintln(w, p.dim(title))
	fmt.Fprintf(w, "%s  %s %s %s %s %s %s\n",
		p.bold(wowHeader),
		p.bold(padRight(colHdr, cols.rangeW)), p.bold(padRight("Date", 10)),
		p.bold(padLeft("Files", cols.filesW)), p.bold(padLeft("LOC", cols.locW)),
		p.bold(padLeft("Net", cols.netW)), p.bold(padLeft("Err", cols.errW)))
	sepW := max(width, cols.lineWidth())
	fmt.Fprintln(w, p.dim(strings.Repeat("─", sepW)))
	return sepW
}

func livingFileCount(pt ReplayPoint) int {
	n := 0
	for _, loc := range pt.FileLOC {
		if loc > 0 {
			n++
		}
	}
	return n
}

func formatChannelStrip(p palette, row [wowChannelCount][2]int, occupied [wowChannelCount]bool, scaleCap int) string {
	var strip strings.Builder
	for c := 0; c < wowChannelCount; c++ {
		if c > 0 {
			strip.WriteByte(' ')
		}
		if cellMagnitude(row[c]) == 0 {
			if occupied[c] {
				strip.WriteString(p.dim("·"))
			} else {
				strip.WriteByte(' ')
			}
			continue
		}
		strip.WriteString(renderHeatCell(p, row[c], scaleCap))
	}
	return strip.String()
}

func renderWowFooter(w io.Writer, p palette, points []ReplayPoint, grid channelGrid, sepW int) {
	first := points[0]
	last := points[len(points)-1]
	net := last.ProdLOC - first.ProdLOC
	fmt.Fprintln(w, p.dim(strings.Repeat("─", sepW)))
	fmt.Fprintln(w, p.bold(wowHeader))
	fmt.Fprintln(w)
	errText := fmt.Sprintf("%s → %s", formatInt(first.Errors), formatInt(last.Errors))
	if last.Errors > 0 {
		errText = p.boldRed(errText)
	} else {
		errText = p.green(errText)
	}
	fmt.Fprintf(w, "Total  %s → %s files  ·  %s → %s prod LOC (%s net)  ·  errors %s\n",
		formatInt(livingFileCount(first)), formatInt(livingFileCount(last)),
		formatInt(first.ProdLOC), formatInt(last.ProdLOC), colorSignedDelta(p, net), errText)
	if grid.maxMag > 0 {
		fmt.Fprintln(w, p.dim(formatScaleLegend(grid)))
	}
	if !grid.zoomed {
		fmt.Fprintln(w, p.dim("zoom: ratchet waterfall --step 1 --channels a-f"))
	}
}

func formatScaleLegend(grid channelGrid) string {
	chUnit := "ch"
	if grid.zoomed {
		chUnit = "sub-ch"
	}
	chLOC := max(1, int(math.Round(grid.chanWidth)))
	if grid.scaleCap < grid.maxMag {
		return fmt.Sprintf("scale A..Z + / a..z - / = rewrite (sqrt, Z = %s LOC/%s, +/- >Z max %s, 1 %s = %s LOC)  ·  unchanged = ·",
			formatInt(grid.scaleCap), chUnit, formatInt(grid.maxMag), chUnit, formatInt(chLOC))
	}
	return fmt.Sprintf("scale A..Z + / a..z - / = rewrite (sqrt, Z = %s LOC/%s, 1 %s = %s LOC)  ·  unchanged = ·",
		formatInt(grid.scaleCap), chUnit, chUnit, formatInt(chLOC))
}

func renderZoomedFiles(w io.Writer, p palette, entries []channelFileEntry) {
	fmt.Fprintln(w)
	if len(entries) == 0 {
		fmt.Fprintln(w, p.dim("no files in this channel range"))
		return
	}
	fmt.Fprintln(w, p.bold("Files in channel range"))
	for _, e := range entries {
		span := fmt.Sprintf("%s..%s", channelLabel(e.startCh), channelLabel(e.endCh))
		if e.startCh == e.endCh {
			span = fmt.Sprintf(" %s  ", channelLabel(e.startCh))
		}
		delta := ""
		if e.totalAdd > 0 || e.totalDel > 0 {
			delta = fmt.Sprintf("  +%s/-%s", formatInt(e.totalAdd), formatInt(e.totalDel))
		}
		sizeText := fmt.Sprintf("%5s LOC", formatInt(e.loc))
		if e.loc == 0 {
			sizeText = p.dim(padLeft("deleted", 9))
		}
		fmt.Fprintf(w, "  %s  %-42s %s%s\n", p.cyan(span), e.path, sizeText, p.dim(delta))
	}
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

func renderHeatCell(p palette, pair [2]int, scaleCap int) string {
	mag := cellMagnitude(pair)
	if mag == 0 || scaleCap <= 0 {
		return " "
	}
	net := pair[0] - pair[1]
	if mag > scaleCap {
		return renderOverflowCell(p, net)
	}
	idx := 0
	if scaleCap > 1 {
		ratio := (math.Sqrt(float64(mag)) - 1) / (math.Sqrt(float64(scaleCap)) - 1)
		idx = int(math.Round(ratio * float64(len(wowGrowDigits)-1)))
		idx = max(0, min(len(wowGrowDigits)-1, idx))
	}
	tier := (idx * 4) / len(wowGrowDigits)
	switch {
	case net > 0:
		return p.wrap(heatGrowCode(tier), wowGrowDigits[idx:idx+1])
	case net < 0:
		return p.wrap(heatShrinkCode(tier), wowShrinkDigits[idx:idx+1])
	default:
		if tier >= 2 {
			return p.wrap("1;38;5;51", "=")
		}
		return p.wrap("38;5;81", "=")
	}
}

func renderOverflowCell(p palette, net int) string {
	switch {
	case net > 0:
		return p.wrap("1;38;5;196", "+")
	case net < 0:
		return p.wrap("1;38;5;46", "-")
	default:
		return p.wrap("1;38;5;51", "=")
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

func colorErrorCount(p palette, count, width int) string {
	text := padLeft(formatInt(count), width)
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
	return header, labels, max(colW, 2)
}

func renderReplayWindowTable(w io.Writer, p palette, points []ReplayPoint, width int) {
	colHdr, labels, rangeW := replayRangeLabels(points)
	cols := computeWowColWidths(points, rangeW)
	locW := max(7, cols.locW)
	header := fmt.Sprintf("%s  %s  %s  %s  %s  %s  %s",
		padRight(colHdr, rangeW), padRight("Date", 10), padLeft("LOC", locW),
		padLeft("Net", cols.netW), padLeft("Err", cols.errW), padRight("State", 5), "Alerts",
	)
	fmt.Fprintln(w, p.bold(header))
	fmt.Fprintln(w, p.dim(strings.Repeat("─", width)))
	alertW := max(14, width-rangeW-locW-cols.netW-cols.errW-27)
	for i, pt := range points {
		alerts := truncateRight(formatRuleCounts(pt.AlertRules), alertW)
		fmt.Fprintf(w, "%s  %s  %s  %s  %s  %s  %s\n",
			padRight(labels[i], rangeW), p.dim(padRight(pt.Date, 10)),
			padLeft(formatInt(pt.ProdLOC), locW), colorReplayNet(p, i, pt, cols.netW),
			colorErrorCount(p, pt.Errors, cols.errW), colorReplayStatus(p, pt.Status, padRight(pt.Status, 5)),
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

func colorReplayNet(p palette, index int, pt ReplayPoint, width int) string {
	if index == 0 {
		return p.dim(padLeft("—", width))
	}
	if pt.NetLOC == 0 {
		if pt.Added > 0 || pt.Deleted > 0 || len(pt.FileDelta) > 0 {
			return p.cyan(padLeft("0", width))
		}
		return p.dim(padLeft("0", width))
	}
	if pt.NetLOC < 0 {
		return p.green(padLeft(formatInt(pt.NetLOC), width))
	}
	text := padLeft("+"+formatInt(pt.NetLOC), width)
	if pt.NetLOC >= 500 {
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
