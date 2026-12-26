package render

import (
	"bytes"
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func almostEq(a, b float64) bool {
	return math.Abs(a-b) < 0.015
}

func TestComputeReplayTrends(t *testing.T) {
	base := int64(1700000000)
	day := int64(86400)
	res := ReplayResult{
		Repo: "alpha",
		Points: []ReplayPoint{
			{Index: 1, Date: "2023-11-14", Unix: base, SHA: "a1", ProdLOC: 100},
			// deltaCommits=4, deltaDays=0.1 -> effDays=0.25, net=40, vpc=10, vpd=160
			{Index: 5, Date: "2023-11-14", Unix: base + int64(0.1*float64(day)), SHA: "a2", ProdLOC: 140, Added: 100, Deleted: 20},
			// deltaCommits=5, deltaDays=2.0, net=100, vpc=20, vpd=50
			{Index: 10, Date: "2023-11-16", Unix: base + int64(2.1*float64(day)), SHA: "a3", ProdLOC: 240, Added: 200, Deleted: 10},
			// deltaCommits=5, deltaDays=5.0, net=150, vpc=30, vpd=30
			{Index: 15, Date: "2023-11-21", Unix: base + int64(7.1*float64(day)), SHA: "a4", ProdLOC: 390, Added: 300, Deleted: 30},
			// deltaCommits=5, deltaDays=2.0, net=50, vpc=10, vpd=25
			{Index: 20, Date: "2023-11-23", Unix: base + int64(9.1*float64(day)), SHA: "a5", ProdLOC: 440, Added: 100, Deleted: 50},
		},
	}

	ComputeReplayTrends(&res, 2)

	if res.MAWindow != 2 {
		t.Fatalf("MAWindow = %d, want 2", res.MAWindow)
	}
	if res.PeakProdLOC != 440 {
		t.Fatalf("PeakProdLOC = %d, want 440", res.PeakProdLOC)
	}

	p1 := res.Points[1]
	if p1.DeltaCommits != 4 || p1.NetLOC != 40 {
		t.Fatalf("p1 delta mismatch: %+v", p1)
	}
	if !almostEq(p1.VelPerCommit, 10) || !almostEq(p1.VelPerDay, 160) {
		t.Fatalf("p1 vel mismatch: vpc=%v vpd=%v", p1.VelPerCommit, p1.VelPerDay)
	}
	if !almostEq(p1.MAVel, 10) || !almostEq(p1.MADelPct, 20) || !almostEq(p1.Accel, 0) {
		t.Fatalf("p1 ma/del/acc mismatch: ma=%v del=%v acc=%v", p1.MAVel, p1.MADelPct, p1.Accel)
	}

	// p2: MA(10,20)=15, weighted del=(20+10)*100/(100+200)=10%, accel=15-10=+5
	p2 := res.Points[2]
	if !almostEq(p2.MAVel, 15) || !almostEq(p2.MADelPct, 10) || !almostEq(p2.Accel, 5) {
		t.Fatalf("p2 mismatch: ma=%v del=%v acc=%v", p2.MAVel, p2.MADelPct, p2.Accel)
	}

	// p3: MA(20,30)=25, weighted del=(10+30)*100/(200+300)=8%, accel=25-15=+10
	p3 := res.Points[3]
	if !almostEq(p3.MAVel, 25) || !almostEq(p3.MADelPct, 8) || !almostEq(p3.Accel, 10) {
		t.Fatalf("p3 mismatch: ma=%v del=%v acc=%v", p3.MAVel, p3.MADelPct, p3.Accel)
	}

	// p4: MA(30,10)=20, weighted del=(30+50)*100/(300+100)=20%, accel=20-25=-5
	p4 := res.Points[4]
	if !almostEq(p4.MAVel, 20) || !almostEq(p4.MADelPct, 20) || !almostEq(p4.Accel, -5) {
		t.Fatalf("p4 mismatch: ma=%v del=%v acc=%v", p4.MAVel, p4.MADelPct, p4.Accel)
	}

	if !almostEq(res.PeakVel, 30) || !almostEq(res.PeakAccel, 10) {
		t.Fatalf("peaks mismatch: peak_vel=%v peak_accel=%v", res.PeakVel, res.PeakAccel)
	}
	if !almostEq(res.EndVel, 20) || !almostEq(res.EndAccel, -5) || !almostEq(res.EndMADelPct, 20) {
		t.Fatalf("ends mismatch: end_vel=%v end_accel=%v end_ma_del=%v", res.EndVel, res.EndAccel, res.EndMADelPct)
	}
}

func TestReplayTextShowsTrends(t *testing.T) {
	res := ReplayResult{
		Repo: "beta",
		Points: []ReplayPoint{
			{Index: 1, Date: "2024-01-01", SHA: "111", ProdLOC: 100},
			{Index: 2, Date: "2024-01-02", SHA: "222", ProdLOC: 120, Added: 25, Deleted: 5, DelPct: 20},
			{Index: 3, Date: "2024-01-03", SHA: "333", ProdLOC: 150, Added: 35, Deleted: 5, DelPct: 14},
		},
		TotalAdded:   60,
		TotalDeleted: 10,
		TotalDelPct:  16,
	}
	ComputeReplayTrends(&res, 2)

	var buf bytes.Buffer
	if err := Replay(&buf, "text", res); err != nil {
		t.Fatalf("Replay text: %v", err)
	}
	out := buf.String()
	for _, want := range []string{"VEL/C", "MA", "ACC", "trend: peak_vel=", "peak_accel=", "end_vel=", "end_ma_del="} {
		if !strings.Contains(out, want) {
			t.Errorf("text output missing %q:\n%s", want, out)
		}
	}
}

func TestRenderHTMLSingleAndMultiRepo(t *testing.T) {
	r1 := ReplayResult{
		Repo: "svc</script>",
		Ref:  "main",
		Points: []ReplayPoint{
			{Index: 1, Date: "2024-01-01", Unix: 1704067200, SHA: "a1", ProdLOC: 1000, Dirs: 4, MaxCmdLOC: 120, BigFiles: 1, GodTypes: 0},
			{Index: 5, Date: "2024-01-05", Unix: 1704412800, SHA: "a2", ProdLOC: 1400, Dirs: 5, Added: 500, Deleted: 50, DelPct: 10, Status: "ALERT", AlertRules: map[string]int{"window-file-creep": 1}},
		},
		TotalAdded:       500,
		TotalDeleted:     50,
		TotalDelPct:      10,
		AlertCheckpoints: 1,
	}
	ComputeReplayTrends(&r1, 3)

	var single bytes.Buffer
	if err := Replay(&single, "html", r1); err != nil {
		t.Fatalf("Replay html: %v", err)
	}
	html1 := single.String()
	for _, want := range []string{"<!DOCTYPE html>", "const DATA = ", "c-loc", "c-vel", "c-acc", "c-del", "Progress 0-100%", "Log"} {
		if !strings.Contains(html1, want) {
			t.Errorf("single HTML missing %q", want)
		}
	}
	if strings.Count(html1, "</script>") != 1 {
		t.Errorf("expected exactly 1 </script> tag, got %d", strings.Count(html1, "</script>"))
	}
	for _, forbidden := range []string{"{{TITLE}}", "{{DATA_JSON}}", "tip.innerHTML"} {
		if strings.Contains(html1, forbidden) {
			t.Errorf("single HTML must not contain %q", forbidden)
		}
	}
	if strings.Contains(html1, "http://") || strings.Contains(html1, "https://") {
		t.Errorf("HTML must have zero external URLs")
	}

	// Ensure placeholder tokens inside repo name cannot hijack template substitution.
	inj := ReplayResult{Repo: "foo{{DATA_JSON}}", Points: r1.Points}
	var injBuf bytes.Buffer
	if err := RenderReplayHTML(&injBuf, inj); err != nil {
		t.Fatalf("RenderReplayHTML inject: %v", err)
	}
	injHTML := injBuf.String()
	if strings.Contains(injHTML, "const DATA = {{DATA_JSON}}") || strings.Contains(injHTML, "<h1>{{TITLE}}</h1>") {
		t.Errorf("template placeholder hijacked or unreplaced")
	}

	r2 := ReplayResult{
		Repo: "worker",
		Ref:  "main",
		Points: []ReplayPoint{
			{Index: 1, Date: "2024-02-01", Unix: 1706745600, SHA: "b1", ProdLOC: 200},
			{Index: 3, Date: "2024-02-04", Unix: 1707004800, SHA: "b2", ProdLOC: 260, Added: 80, Deleted: 20, DelPct: 25},
		},
		TotalAdded:   80,
		TotalDeleted: 20,
		TotalDelPct:  25,
	}
	ComputeReplayTrends(&r2, 3)

	var multi bytes.Buffer
	if err := RenderChartHTML(&multi, []ReplayResult{r1, r2}); err != nil {
		t.Fatalf("RenderChartHTML: %v", err)
	}
	html2 := multi.String()
	if !strings.Contains(html2, "ratchet chart: 2 repos") {
		t.Errorf("multi HTML missing title")
	}
	// Extract embedded JSON and ensure it parses back into both repos.
	start := strings.Index(html2, "const DATA = ")
	if start < 0 {
		t.Fatalf("missing const DATA")
	}
	rest := html2[start+len("const DATA = "):]
	end := strings.Index(rest, ";\n")
	if end < 0 {
		t.Fatalf("missing end of DATA statement")
	}
	rawJSON := strings.ReplaceAll(rest[:end], `<\/`, "</")
	var decoded []ReplayResult
	if err := json.Unmarshal([]byte(rawJSON), &decoded); err != nil {
		t.Fatalf("embedded JSON unmarshal failed: %v", err)
	}
	if len(decoded) != 2 || decoded[0].Repo != "svc</script>" || decoded[1].Repo != "worker" {
		t.Fatalf("unexpected decoded repos: %+v", decoded)
	}
}
