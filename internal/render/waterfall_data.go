package render

import "sort"

type WaterfallFile struct {
	Path     string `json:"path"`
	PeakLOC  int    `json:"peak_loc"`
	EndLOC   int    `json:"end_loc"`
	TotalAdd int    `json:"total_add"`
	TotalDel int    `json:"total_del"`
}

type WaterfallRow struct {
	Index   int      `json:"index"`
	Range   string   `json:"range"`
	Date    string   `json:"date"`
	SHA     string   `json:"sha"`
	Subject string   `json:"subject,omitempty"`
	Files   int      `json:"files"`
	LOC     int      `json:"loc"`
	Net     int      `json:"net"`
	Added   int      `json:"added"`
	Deleted int      `json:"deleted"`
	Errors  int      `json:"errors"`
	Changes [][4]int `json:"changes,omitempty"`
}

type WaterfallData struct {
	Repo        string          `json:"repo"`
	StartFiles  int             `json:"start_files"`
	EndFiles    int             `json:"end_files"`
	StartLOC    int             `json:"start_loc"`
	EndLOC      int             `json:"end_loc"`
	NetLOC      int             `json:"net_loc"`
	StartErrors int             `json:"start_errors"`
	EndErrors   int             `json:"end_errors"`
	Files       []WaterfallFile `json:"files"`
	Init        [][2]int        `json:"init,omitempty"`
	Rows        []WaterfallRow  `json:"rows"`
}

func BuildWaterfallData(res ReplayResult) WaterfallData {
	out := WaterfallData{
		Repo:  res.Repo,
		Files: []WaterfallFile{},
		Rows:  []WaterfallRow{},
	}
	if len(res.Points) == 0 {
		return out
	}
	order, slots, _ := buildTreeSlots(res.Points)
	indexByPath := make(map[string]int, len(order))
	files := make([]WaterfallFile, len(order))
	lastLOC := res.Points[len(res.Points)-1].FileLOC
	for i, path := range order {
		indexByPath[path] = i
		files[i] = WaterfallFile{
			Path:    path,
			PeakLOC: slots[path].loc,
			EndLOC:  lastLOC[path],
		}
	}

	first := res.Points[0]
	last := res.Points[len(res.Points)-1]
	_, labels, _ := replayRangeLabels(res.Points)

	out.StartFiles = livingFileCount(first)
	out.EndFiles = livingFileCount(last)
	out.StartLOC = first.ProdLOC
	out.EndLOC = last.ProdLOC
	out.NetLOC = last.ProdLOC - first.ProdLOC
	out.StartErrors = first.Errors
	out.EndErrors = last.Errors
	out.Init = buildInitialLOC(order, first.FileLOC)
	out.Rows = buildSpectrogramRows(res.Points, labels, indexByPath, files)
	out.Files = files
	return out
}

func buildInitialLOC(order []string, fileLOC map[string]int) [][2]int {
	var init [][2]int
	for idx, path := range order {
		if loc := fileLOC[path]; loc > 0 {
			init = append(init, [2]int{idx, loc})
		}
	}
	return init
}

func buildSpectrogramRows(points []ReplayPoint, labels []string, indexByPath map[string]int, files []WaterfallFile) []WaterfallRow {
	rows := make([]WaterfallRow, len(points))
	for i, pt := range points {
		var changes [][4]int
		if i == 0 && len(points) == 1 {
			changes = seedSingleRowChanges(pt.FileLOC, indexByPath)
		} else if i > 0 {
			changes = collectRowChanges(pt, points[i-1].FileLOC, indexByPath, files)
		}
		rows[i] = WaterfallRow{
			Index:   pt.Index,
			Range:   labels[i],
			Date:    pt.Date,
			SHA:     pt.SHA,
			Subject: pt.Subject,
			Files:   livingFileCount(pt),
			LOC:     pt.ProdLOC,
			Net:     pt.NetLOC,
			Added:   pt.Added,
			Deleted: pt.Deleted,
			Errors:  pt.Errors,
			Changes: changes,
		}
	}
	return rows
}

func seedSingleRowChanges(fileLOC map[string]int, indexByPath map[string]int) [][4]int {
	var out [][4]int
	for path, loc := range fileLOC {
		if loc <= 0 {
			continue
		}
		if idx, ok := indexByPath[path]; ok {
			out = append(out, [4]int{idx, loc, loc, 0})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i][0] < out[j][0] })
	return out
}

func collectRowChanges(pt ReplayPoint, prevLOC map[string]int, indexByPath map[string]int, files []WaterfallFile) [][4]int {
	indices := collectTouchedFileIndices(pt, prevLOC, indexByPath)
	if len(indices) == 0 {
		return nil
	}
	out := make([][4]int, 0, len(indices))
	for _, idx := range indices {
		path := files[idx].Path
		pair := pt.FileDelta[path]
		curLOC := pt.FileLOC[path]
		files[idx].TotalAdd += pair[0]
		files[idx].TotalDel += pair[1]
		out = append(out, [4]int{idx, curLOC, pair[0], pair[1]})
	}
	return out
}

func collectTouchedFileIndices(pt ReplayPoint, prevLOC map[string]int, indexByPath map[string]int) []int {
	touched := map[int]struct{}{}
	mark := func(path string) {
		if idx, ok := indexByPath[path]; ok {
			touched[idx] = struct{}{}
		}
	}
	for path, pair := range pt.FileDelta {
		if pair[0] > 0 || pair[1] > 0 {
			mark(path)
		}
	}
	for path, loc := range pt.FileLOC {
		if loc != prevLOC[path] {
			mark(path)
		}
	}
	for path, loc := range prevLOC {
		if loc != pt.FileLOC[path] {
			mark(path)
		}
	}
	indices := make([]int, 0, len(touched))
	for idx := range touched {
		indices = append(indices, idx)
	}
	sort.Ints(indices)
	return indices
}
