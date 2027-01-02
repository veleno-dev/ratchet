package render

import (
	"math"
	"sort"
	"strings"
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
	order      []string
	rows       [][wowChannelCount][2]int
	occupied   [][wowChannelCount]bool
	slots      map[string]fileSpan
	maxMag     int
	scaleCap   int
	peakLOC    int
	winStart   float64
	winEnd     float64
	chanWidth  float64
	zoomed     bool
	zoomRange  [2]int
	zoomedList []channelFileEntry
}

func buildChannelGrid(res ReplayResult) channelGrid {
	points := res.Points
	if len(points) == 0 {
		return channelGrid{}
	}
	order, slots, totalSpan := buildTreeSlots(points)
	winStart, winEnd, zoomed, zoomRange := resolveChannelWindow(totalSpan, res.ChannelRange)
	chanW := math.Max(1e-9, (winEnd-winStart)/float64(wowChannelCount))
	grid := channelGrid{
		order:     order,
		rows:      make([][wowChannelCount][2]int, len(points)),
		occupied:  make([][wowChannelCount]bool, len(points)),
		slots:     slots,
		peakLOC:   totalSpan,
		winStart:  winStart,
		winEnd:    winEnd,
		chanWidth: chanW,
		zoomed:    zoomed,
		zoomRange: zoomRange,
	}
	totals := map[string][2]int{}
	for i, pt := range points {
		grid.markOccupied(i, pt.FileLOC)
		if i == 0 && len(points) == 1 {
			grid.seedInitialRow(0, pt.FileLOC)
		} else if i > 0 {
			grid.accumulateRow(i, pt, points[i-1].FileLOC, totals)
		}
	}
	grid.scaleCap = computeScaleCap(grid.rows, grid.maxMag)
	if zoomed {
		lastLOC := points[len(points)-1].FileLOC
		grid.zoomedList = grid.buildZoomedFileList(order, lastLOC, totals)
	}
	return grid
}

func computeScaleCap(rows [][wowChannelCount][2]int, maxMag int) int {
	if maxMag <= 1 {
		return maxMag
	}
	var mags []int
	for _, row := range rows {
		for _, pair := range row {
			if mag := cellMagnitude(pair); mag > 0 {
				mags = append(mags, mag)
			}
		}
	}
	if len(mags) < 20 {
		return maxMag
	}
	sort.Ints(mags)
	idx := int(math.Ceil(float64(len(mags))*0.95)) - 1
	idx = max(0, min(len(mags)-1, idx))
	p95 := max(1, mags[idx])
	if maxMag < p95*3/2 {
		return maxMag
	}
	return p95
}

func buildTreeSlots(points []ReplayPoint) ([]string, map[string]fileSpan, int) {
	maxLOC := map[string]int{}
	for _, pt := range points {
		for f, loc := range pt.FileLOC {
			if loc > maxLOC[f] {
				maxLOC[f] = loc
			}
		}
		for f, pair := range pt.FileDelta {
			if _, ok := maxLOC[f]; !ok {
				maxLOC[f] = max(1, pair[0], pair[1])
			}
		}
	}
	order := make([]string, 0, len(maxLOC))
	for f, loc := range maxLOC {
		if loc > 0 {
			order = append(order, f)
		}
	}
	sort.Slice(order, func(i, j int) bool {
		return compareTreePaths(order[i], order[j]) < 0
	})
	slots := make(map[string]fileSpan, len(order))
	cursor := 0.0
	for _, f := range order {
		loc := maxLOC[f]
		slots[f] = fileSpan{start: cursor, end: cursor + float64(loc), loc: loc}
		cursor += float64(loc)
	}
	return order, slots, max(1, int(math.Ceil(cursor)))
}

func compareTreePaths(a, b string) int {
	sa := strings.Split(a, "/")
	sb := strings.Split(b, "/")
	limit := min(len(sa), len(sb))
	for i := 0; i < limit; i++ {
		if sa[i] != sb[i] {
			if sa[i] < sb[i] {
				return -1
			}
			return 1
		}
	}
	return len(sa) - len(sb)
}

func resolveChannelWindow(totalSpan int, chRange [2]int) (winStart, winEnd float64, zoomed bool, zr [2]int) {
	baseW := float64(totalSpan) / float64(wowChannelCount)
	if chRange[0] >= 1 && chRange[1] >= chRange[0] && chRange[1] <= wowChannelCount {
		return float64(chRange[0]-1) * baseW, float64(chRange[1]) * baseW, true, chRange
	}
	return 0, float64(totalSpan), false, [2]int{1, wowChannelCount}
}

func (g *channelGrid) channelBounds(start, end float64) (int, int, bool) {
	ovStart := math.Max(start, g.winStart)
	ovEnd := math.Min(end, g.winEnd)
	if ovEnd <= ovStart {
		return 0, 0, false
	}
	firstCh := max(0, int(math.Floor((ovStart-g.winStart)/g.chanWidth)))
	lastCh := min(wowChannelCount-1, int(math.Floor((ovEnd-g.winStart-1e-9)/g.chanWidth)))
	if lastCh < firstCh {
		lastCh = firstCh
	}
	return firstCh, lastCh, true
}

func (g *channelGrid) markOccupied(rowIdx int, fileLOC map[string]int) {
	for f, loc := range fileLOC {
		if loc <= 0 {
			continue
		}
		sp, ok := g.slots[f]
		if !ok {
			continue
		}
		firstCh, lastCh, ok := g.channelBounds(sp.start, math.Min(sp.end, sp.start+float64(loc)))
		if !ok {
			continue
		}
		for c := firstCh; c <= lastCh; c++ {
			g.occupied[rowIdx][c] = true
		}
	}
}

func (g *channelGrid) seedInitialRow(rowIdx int, fileLOC map[string]int) {
	var raw [wowChannelCount][2]float64
	for f, loc := range fileLOC {
		if loc <= 0 {
			continue
		}
		if sp, ok := g.slots[f]; ok {
			g.projectSpan(&raw, activeFileSpan(sp, loc, 0), loc, 0)
		}
	}
	g.finalizeRow(rowIdx, raw)
}

func (g *channelGrid) accumulateRow(rowIdx int, pt ReplayPoint, prevLOC map[string]int, totals map[string][2]int) {
	var raw [wowChannelCount][2]float64
	for f, pair := range pt.FileDelta {
		added, deleted := pair[0], pair[1]
		if added == 0 && deleted == 0 {
			continue
		}
		sp, ok := g.slots[f]
		if !ok || sp.end <= sp.start {
			continue
		}
		cur := totals[f]
		cur[0] += added
		cur[1] += deleted
		totals[f] = cur
		g.projectSpan(&raw, activeFileSpan(sp, pt.FileLOC[f], prevLOC[f]), added, deleted)
	}
	g.finalizeRow(rowIdx, raw)
}

func activeFileSpan(sp fileSpan, curLOC, prevLOC int) fileSpan {
	spanLOC := max(curLOC, prevLOC)
	if spanLOC <= 0 {
		return sp
	}
	end := math.Min(sp.end, sp.start+float64(spanLOC))
	if end <= sp.start {
		return sp
	}
	return fileSpan{start: sp.start, end: end, loc: spanLOC}
}

func (g *channelGrid) projectSpan(raw *[wowChannelCount][2]float64, sp fileSpan, added, deleted int) {
	firstCh, lastCh, ok := g.channelBounds(sp.start, sp.end)
	if !ok {
		return
	}
	ovStart := math.Max(sp.start, g.winStart)
	ovEnd := math.Min(sp.end, g.winEnd)
	fileLen := sp.end - sp.start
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

func (g *channelGrid) buildZoomedFileList(order []string, headLOC map[string]int, totals map[string][2]int) []channelFileEntry {
	var out []channelFileEntry
	for _, f := range order {
		sp, ok := g.slots[f]
		if !ok {
			continue
		}
		firstCh, lastCh, ok := g.channelBounds(sp.start, sp.end)
		if !ok {
			continue
		}
		t := totals[f]
		out = append(out, channelFileEntry{
			path: f, loc: headLOC[f], startCh: firstCh + 1, endCh: lastCh + 1, totalAdd: t[0], totalDel: t[1],
		})
	}
	return out
}

type cliHeatCell struct {
	ch   string
	kind string
	tier int
}

func classifyHeatCell(pair [2]int, scaleCap int) cliHeatCell {
	mag := cellMagnitude(pair)
	if mag == 0 || scaleCap <= 0 {
		return cliHeatCell{}
	}
	net := pair[0] - pair[1]
	if mag > scaleCap {
		switch {
		case net > 0:
			return cliHeatCell{ch: "+", kind: "over-grow", tier: 3}
		case net < 0:
			return cliHeatCell{ch: "-", kind: "over-shrink", tier: 3}
		default:
			return cliHeatCell{ch: "=", kind: "rewrite", tier: 3}
		}
	}
	idx := 0
	if scaleCap > 1 {
		ratio := (math.Sqrt(float64(mag)) - 1) / (math.Sqrt(float64(scaleCap)) - 1)
		idx = max(0, min(len(wowGrowDigits)-1, int(math.Round(ratio*float64(len(wowGrowDigits)-1)))))
	}
	tier := (idx * 4) / len(wowGrowDigits)
	switch {
	case net > 0:
		return cliHeatCell{ch: wowGrowDigits[idx : idx+1], kind: "grow", tier: tier}
	case net < 0:
		return cliHeatCell{ch: wowShrinkDigits[idx : idx+1], kind: "shrink", tier: tier}
	default:
		return cliHeatCell{ch: "=", kind: "rewrite", tier: tier}
	}
}
