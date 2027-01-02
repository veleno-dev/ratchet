package render

import (
	"math"
	"sort"
)

const (
	wowChannelCount  = 36
	wowChannelLabels = "0123456789abcdefghijklmnopqrstuvwxyz"
)

func channelLabel(oneBased int) string {
	if oneBased < 1 || oneBased > len(wowChannelLabels) {
		return "?"
	}
	return wowChannelLabels[oneBased-1 : oneBased]
}

type fileSpan struct {
	start float64
	end   float64
	loc   int
}

type channelFileEntry struct {
	path     string
	loc      int
	startCh  int
	endCh    int
	totalAdd int
	totalDel int
}

type channelGrid struct {
	rows       [][wowChannelCount][2]int
	occupied   [][wowChannelCount]bool
	maxMag     int
	peakLOC    int
	winStart   float64
	winEnd     float64
	chanWidth  float64
	zoomed     bool
	zoomRange  [2]int
	zoomedList []channelFileEntry
}

type rowLayout struct {
	spans map[string]fileSpan
	total float64
}

func buildChannelGrid(res ReplayResult) channelGrid {
	points := res.Points
	if len(points) == 0 {
		return channelGrid{}
	}
	order := resolveFileOrder(res)
	layouts, headSpans, peakLOC := buildRowLayouts(order, points)
	winStart, winEnd, zoomed, zoomRange := resolveChannelWindow(peakLOC, res.ChannelRange)
	chanW := math.Max(1e-9, (winEnd-winStart)/float64(wowChannelCount))
	grid := channelGrid{
		rows:      make([][wowChannelCount][2]int, len(points)),
		occupied:  make([][wowChannelCount]bool, len(points)),
		peakLOC:   peakLOC,
		winStart:  winStart,
		winEnd:    winEnd,
		chanWidth: chanW,
		zoomed:    zoomed,
		zoomRange: zoomRange,
	}
	totals := map[string][2]int{}
	for i, pt := range points {
		grid.markOccupied(i, layouts[i].total)
		if i == 0 && len(points) == 1 {
			grid.seedInitialRow(0, layouts[0].spans)
		} else if i > 0 {
			grid.accumulateRow(i, pt.FileDelta, layouts[i].spans, totals)
		}
	}
	if zoomed {
		grid.zoomedList = grid.buildZoomedFileList(order, headSpans, totals)
	}
	return grid
}

func buildRowLayouts(order []string, points []ReplayPoint) ([]rowLayout, map[string]fileSpan, int) {
	layouts := make([]rowLayout, len(points))
	peak := 1
	var prevSpans map[string]fileSpan
	var prevTotal float64
	for i, pt := range points {
		curSpans, curTotal := layoutFileSpans(order, pt.FileLOC)
		rowSpans, rowTotal := curSpans, curTotal
		if i > 0 {
			rowSpans, rowTotal = extendRowSpans(order, prevSpans, prevTotal, pt.FileLOC)
		}
		layouts[i] = rowLayout{spans: rowSpans, total: rowTotal}
		peak = max(peak, int(math.Ceil(rowTotal)), pt.ProdLOC)
		prevSpans, prevTotal = curSpans, curTotal
	}
	return layouts, prevSpans, peak
}

func extendRowSpans(order []string, prev map[string]fileSpan, prevTotal float64, curLOC map[string]int) (map[string]fileSpan, float64) {
	spans := make(map[string]fileSpan, len(prev)+len(curLOC))
	for f, sp := range prev {
		spans[f] = sp
	}
	cursor := prevTotal
	for _, f := range order {
		if _, existed := prev[f]; existed {
			continue
		}
		loc := curLOC[f]
		if loc <= 0 {
			continue
		}
		spans[f] = fileSpan{start: cursor, end: cursor + float64(loc), loc: loc}
		cursor += float64(loc)
	}
	return spans, cursor
}

func (g *channelGrid) markOccupied(rowIdx int, totalLOC float64) {
	for c := 0; c < wowChannelCount; c++ {
		if g.winStart+float64(c)*g.chanWidth < totalLOC-1e-9 {
			g.occupied[rowIdx][c] = true
		}
	}
}

func resolveChannelWindow(peakLOC int, chRange [2]int) (winStart, winEnd float64, zoomed bool, zr [2]int) {
	baseW := float64(peakLOC) / float64(wowChannelCount)
	if chRange[0] >= 1 && chRange[1] >= chRange[0] && chRange[1] <= wowChannelCount {
		return float64(chRange[0]-1) * baseW, float64(chRange[1]) * baseW, true, chRange
	}
	return 0, float64(peakLOC), false, [2]int{1, wowChannelCount}
}

func resolveFileOrder(res ReplayResult) []string {
	seen := make(map[string]bool, len(res.FileOrder))
	order := make([]string, 0, len(res.FileOrder))
	for _, f := range res.FileOrder {
		if !seen[f] {
			seen[f] = true
			order = append(order, f)
		}
	}
	for _, pt := range res.Points {
		var extra []string
		for f := range pt.FileLOC {
			if !seen[f] {
				seen[f] = true
				extra = append(extra, f)
			}
		}
		for f := range pt.FileDelta {
			if !seen[f] {
				seen[f] = true
				extra = append(extra, f)
			}
		}
		sort.Strings(extra)
		order = append(order, extra...)
	}
	return order
}

func layoutFileSpans(order []string, fileLOC map[string]int) (map[string]fileSpan, float64) {
	spans := make(map[string]fileSpan, len(fileLOC))
	cursor := 0.0
	for _, f := range order {
		loc := fileLOC[f]
		if loc <= 0 {
			continue
		}
		spans[f] = fileSpan{start: cursor, end: cursor + float64(loc), loc: loc}
		cursor += float64(loc)
	}
	return spans, cursor
}

func (g *channelGrid) seedInitialRow(rowIdx int, spans map[string]fileSpan) {
	var raw [wowChannelCount][2]float64
	for _, sp := range spans {
		g.projectSpan(&raw, sp, sp.loc, 0)
	}
	g.finalizeRow(rowIdx, raw)
}

func (g *channelGrid) accumulateRow(rowIdx int, deltas map[string][2]int, rowSpans map[string]fileSpan, totals map[string][2]int) {
	var raw [wowChannelCount][2]float64
	for f, pair := range deltas {
		added, deleted := pair[0], pair[1]
		if added == 0 && deleted == 0 {
			continue
		}
		sp, ok := rowSpans[f]
		if !ok || sp.end <= sp.start {
			continue
		}
		cur := totals[f]
		cur[0] += added
		cur[1] += deleted
		totals[f] = cur
		g.projectSpan(&raw, sp, added, deleted)
	}
	g.finalizeRow(rowIdx, raw)
}

func (g *channelGrid) projectSpan(raw *[wowChannelCount][2]float64, sp fileSpan, added, deleted int) {
	ovStart := math.Max(sp.start, g.winStart)
	ovEnd := math.Min(sp.end, g.winEnd)
	if ovEnd <= ovStart {
		return
	}
	fileLen := sp.end - sp.start
	firstCh := max(0, int(math.Floor((ovStart-g.winStart)/g.chanWidth)))
	lastCh := min(wowChannelCount-1, int(math.Floor((ovEnd-g.winStart-1e-9)/g.chanWidth)))
	for c := firstCh; c <= lastCh; c++ {
		cStart := g.winStart + float64(c)*g.chanWidth
		cEnd := cStart + g.chanWidth
		seg := math.Min(ovEnd, cEnd) - math.Max(ovStart, cStart)
		if seg <= 0 {
			continue
		}
		frac := seg / fileLen
		raw[c][0] += float64(added) * frac
		raw[c][1] += float64(deleted) * frac
	}
}

func (g *channelGrid) finalizeRow(rowIdx int, raw [wowChannelCount][2]float64) {
	for c := 0; c < wowChannelCount; c++ {
		a := roundNonZero(raw[c][0])
		d := roundNonZero(raw[c][1])
		if a == 0 && d == 0 {
			continue
		}
		pair := [2]int{a, d}
		g.rows[rowIdx][c] = pair
		if mag := cellMagnitude(pair); mag > g.maxMag {
			g.maxMag = mag
		}
	}
}

func roundNonZero(v float64) int {
	if v <= 0 {
		return 0
	}
	n := int(math.Round(v))
	if n < 1 {
		return 1
	}
	return n
}

func (g *channelGrid) buildZoomedFileList(order []string, spans map[string]fileSpan, totals map[string][2]int) []channelFileEntry {
	var out []channelFileEntry
	for _, f := range order {
		sp, ok := spans[f]
		if !ok || sp.end <= g.winStart || sp.start >= g.winEnd {
			continue
		}
		ovStart := math.Max(sp.start, g.winStart)
		ovEnd := math.Min(sp.end, g.winEnd)
		startCh := max(1, int(math.Floor((ovStart-g.winStart)/g.chanWidth))+1)
		endCh := min(wowChannelCount, int(math.Floor((ovEnd-g.winStart-1e-9)/g.chanWidth))+1)
		if endCh < startCh {
			endCh = startCh
		}
		t := totals[f]
		out = append(out, channelFileEntry{
			path: f, loc: sp.loc, startCh: startCh, endCh: endCh, totalAdd: t[0], totalDel: t[1],
		})
	}
	return out
}
