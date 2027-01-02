package render

import (
	"fmt"
	"math"
	"path"
)

type WaterfallCell struct {
	Ch   string `json:"ch"`
	Kind string `json:"kind,omitempty"`
	Tier int    `json:"tier,omitempty"`
	Add  int    `json:"add,omitempty"`
	Del  int    `json:"del,omitempty"`
}

type WaterfallRow struct {
	Range   string          `json:"range"`
	Date    string          `json:"date"`
	SHA     string          `json:"sha"`
	Files   int             `json:"files"`
	LOC     int             `json:"loc"`
	Net     int             `json:"net"`
	Added   int             `json:"added"`
	Deleted int             `json:"deleted"`
	Errors  int             `json:"errors"`
	Cells   []WaterfallCell `json:"cells"`
}

type WaterfallChannelInfo struct {
	Label     string   `json:"label"`
	TopDir    string   `json:"top_dir,omitempty"`
	Files     []string `json:"files,omitempty"`
	FileCount int      `json:"file_count"`
}

type WaterfallFile struct {
	Span string `json:"span"`
	Path string `json:"path"`
	LOC  int    `json:"loc"`
	Add  int    `json:"add"`
	Del  int    `json:"del"`
}

type WaterfallData struct {
	Repo        string                 `json:"repo"`
	Channels    []string               `json:"channels"`
	ChannelInfo []WaterfallChannelInfo `json:"channel_info"`
	Zoomed      bool                   `json:"zoomed"`
	ZoomStart   string                 `json:"zoom_start,omitempty"`
	ZoomEnd     string                 `json:"zoom_end,omitempty"`
	ScaleCap    int                    `json:"scale_cap"`
	MaxMag      int                    `json:"max_mag"`
	ChanLOC     int                    `json:"chan_loc"`
	StartFiles  int                    `json:"start_files"`
	EndFiles    int                    `json:"end_files"`
	StartLOC    int                    `json:"start_loc"`
	EndLOC      int                    `json:"end_loc"`
	NetLOC      int                    `json:"net_loc"`
	StartErrors int                    `json:"start_errors"`
	EndErrors   int                    `json:"end_errors"`
	Rows        []WaterfallRow         `json:"rows"`
	Files       []WaterfallFile        `json:"files,omitempty"`
}

func BuildWaterfallData(res ReplayResult) WaterfallData {
	channels := make([]string, wowChannelCount)
	for c := 0; c < wowChannelCount; c++ {
		channels[c] = channelLabel(c + 1)
	}
	out := WaterfallData{
		Repo:     res.Repo,
		Channels: channels,
	}
	if len(res.Points) == 0 {
		return out
	}
	grid := buildChannelGrid(res)
	_, labels, _ := replayRangeLabels(res.Points)
	first := res.Points[0]
	last := res.Points[len(res.Points)-1]

	out.Zoomed = grid.zoomed
	if grid.zoomed {
		out.ZoomStart = channelLabel(grid.zoomRange[0])
		out.ZoomEnd = channelLabel(grid.zoomRange[1])
	}
	out.ScaleCap = grid.scaleCap
	out.MaxMag = grid.maxMag
	out.ChanLOC = max(1, int(math.Round(grid.chanWidth)))
	out.StartFiles = livingFileCount(first)
	out.EndFiles = livingFileCount(last)
	out.StartLOC = first.ProdLOC
	out.EndLOC = last.ProdLOC
	out.NetLOC = last.ProdLOC - first.ProdLOC
	out.StartErrors = first.Errors
	out.EndErrors = last.Errors
	out.ChannelInfo = buildChannelInfo(grid)
	out.Rows = buildWaterfallRows(grid, res.Points, labels)
	if grid.zoomed {
		out.Files = buildWaterfallFiles(grid.zoomedList)
	}
	return out
}

func buildWaterfallRows(grid channelGrid, points []ReplayPoint, labels []string) []WaterfallRow {
	rows := make([]WaterfallRow, len(points))
	for i, pt := range points {
		cells := make([]WaterfallCell, wowChannelCount)
		for c := 0; c < wowChannelCount; c++ {
			cells[c] = buildWaterfallCell(grid.rows[i][c], grid.occupied[i][c], grid.scaleCap)
		}
		rows[i] = WaterfallRow{
			Range:   labels[i],
			Date:    pt.Date,
			SHA:     pt.SHA,
			Files:   livingFileCount(pt),
			LOC:     pt.ProdLOC,
			Net:     pt.NetLOC,
			Added:   pt.Added,
			Deleted: pt.Deleted,
			Errors:  pt.Errors,
			Cells:   cells,
		}
	}
	return rows
}

func buildWaterfallCell(pair [2]int, occupied bool, scaleCap int) WaterfallCell {
	mag := cellMagnitude(pair)
	if mag == 0 || scaleCap <= 0 {
		if occupied {
			return WaterfallCell{Ch: "·", Kind: "dot"}
		}
		return WaterfallCell{}
	}
	net := pair[0] - pair[1]
	if mag > scaleCap {
		return buildOverflowCell(pair, net)
	}
	idx := 0
	if scaleCap > 1 {
		ratio := (math.Sqrt(float64(mag)) - 1) / (math.Sqrt(float64(scaleCap)) - 1)
		idx = max(0, min(len(wowGrowDigits)-1, int(math.Round(ratio*float64(len(wowGrowDigits)-1)))))
	}
	tier := (idx * 4) / len(wowGrowDigits)
	switch {
	case net > 0:
		return WaterfallCell{Ch: wowGrowDigits[idx : idx+1], Kind: "grow", Tier: tier, Add: pair[0], Del: pair[1]}
	case net < 0:
		return WaterfallCell{Ch: wowShrinkDigits[idx : idx+1], Kind: "shrink", Tier: tier, Add: pair[0], Del: pair[1]}
	default:
		return WaterfallCell{Ch: "=", Kind: "rewrite", Tier: tier, Add: pair[0], Del: pair[1]}
	}
}

func buildOverflowCell(pair [2]int, net int) WaterfallCell {
	switch {
	case net > 0:
		return WaterfallCell{Ch: "+", Kind: "over-grow", Tier: 3, Add: pair[0], Del: pair[1]}
	case net < 0:
		return WaterfallCell{Ch: "-", Kind: "over-shrink", Tier: 3, Add: pair[0], Del: pair[1]}
	default:
		return WaterfallCell{Ch: "=", Kind: "rewrite", Tier: 3, Add: pair[0], Del: pair[1]}
	}
}

func buildChannelInfo(grid channelGrid) []WaterfallChannelInfo {
	info := make([]WaterfallChannelInfo, wowChannelCount)
	dirCounts := make([]map[string]int, wowChannelCount)
	for c := 0; c < wowChannelCount; c++ {
		info[c].Label = channelLabel(c + 1)
		dirCounts[c] = map[string]int{}
	}
	for _, f := range grid.order {
		sp, ok := grid.slots[f]
		if !ok {
			continue
		}
		firstCh, lastCh, ok := grid.channelBounds(sp.start, sp.end)
		if !ok {
			continue
		}
		dir := path.Dir(f)
		for c := firstCh; c <= lastCh; c++ {
			info[c].FileCount++
			dirCounts[c][dir]++
			if len(info[c].Files) < 6 {
				info[c].Files = append(info[c].Files, f)
			}
		}
	}
	for c := 0; c < wowChannelCount; c++ {
		info[c].TopDir = dominantDir(dirCounts[c])
	}
	return info
}

func dominantDir(counts map[string]int) string {
	bestDir, bestN := "", 0
	for dir, n := range counts {
		if n > bestN || (n == bestN && dir < bestDir) {
			bestDir, bestN = dir, n
		}
	}
	return bestDir
}

func buildWaterfallFiles(entries []channelFileEntry) []WaterfallFile {
	out := make([]WaterfallFile, len(entries))
	for i, e := range entries {
		span := fmt.Sprintf("%s..%s", channelLabel(e.startCh), channelLabel(e.endCh))
		if e.startCh == e.endCh {
			span = channelLabel(e.startCh)
		}
		out[i] = WaterfallFile{
			Span: span,
			Path: e.path,
			LOC:  e.loc,
			Add:  e.totalAdd,
			Del:  e.totalDel,
		}
	}
	return out
}
