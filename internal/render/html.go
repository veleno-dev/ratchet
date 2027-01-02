package render

import (
	"encoding/json"
	"fmt"
	"html"
	"io"
	"strings"
)

// RenderReplayHTML renders a single ReplayResult as a standalone offline HTML dashboard.
func RenderReplayHTML(w io.Writer, res ReplayResult) error {
	return RenderChartHTML(w, []ReplayResult{res})
}

// RenderChartHTML renders one or more ReplayResults as a standalone offline HTML/SVG dashboard.
func RenderChartHTML(w io.Writer, results []ReplayResult) error {
	if len(results) == 0 {
		return fmt.Errorf("chart: at least one replay result is required")
	}

	copied := make([]ReplayResult, len(results))
	for i, r := range results {
		if strings.TrimSpace(r.Repo) == "" {
			r.Repo = fmt.Sprintf("repo-%d", i+1)
		}
		copied[i] = r
	}

	payload, err := json.Marshal(copied)
	if err != nil {
		return fmt.Errorf("chart: marshal replay data: %w", err)
	}
	// Prevent accidental closing of the inline script tag.
	safeJSON := strings.ReplaceAll(string(payload), "</", `<\/`)

	title := fmt.Sprintf("ratchet waterfall: %s", copied[0].Repo)
	if len(copied) > 1 {
		title = fmt.Sprintf("ratchet chart: %d repos", len(copied))
	}

	_, err = strings.NewReplacer(
		"{{TITLE}}", html.EscapeString(title),
		"{{DATA_JSON}}", safeJSON,
	).WriteString(w, chartHTMLTemplate)
	return err
}
