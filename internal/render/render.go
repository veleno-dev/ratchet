package render

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/veleno-dev/ratchet/internal/analyze"
	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
)

type ReplayPoint struct {
	Index        int            `json:"index"`
	Date         string         `json:"date"`
	Unix         int64          `json:"unix,omitempty"`
	SHA          string         `json:"sha"`
	ProdLOC      int            `json:"prod_loc"`
	Dirs         int            `json:"dirs"`
	Added        int            `json:"added"`
	Deleted      int            `json:"deleted"`
	DelPct       int            `json:"del_pct"`
	DeltaCommits int            `json:"delta_commits,omitempty"`
	DeltaDays    float64        `json:"delta_days,omitempty"`
	NetLOC       int            `json:"net_loc,omitempty"`
	VelPerCommit float64        `json:"vel_per_commit,omitempty"`
	VelPerDay    float64        `json:"vel_per_day,omitempty"`
	MAVel        float64        `json:"ma_vel,omitempty"`
	MADelPct     float64        `json:"ma_del_pct,omitempty"`
	Accel        float64        `json:"accel,omitempty"`
	MaxCmdLOC    int            `json:"max_cmd_loc"`
	BigFiles     int            `json:"big_files"`
	GodTypes     int            `json:"god_types"`
	TestOnly     int            `json:"test_only"`
	Parallels    int            `json:"parallels"`
	Unwired      int            `json:"unwired"`
	FrozenLOC    int            `json:"frozen_loc,omitempty"`
	Status       string         `json:"status,omitempty"`
	BaseSHA      string         `json:"base_sha,omitempty"`
	WinCommits   int            `json:"window_commits,omitempty"`
	AlertRules   map[string]int `json:"alert_rules,omitempty"`
}

type ReplayFirstAlert struct {
	Index int            `json:"index"`
	Date  string         `json:"date"`
	SHA   string         `json:"sha"`
	Rules map[string]int `json:"rules"`
}

type ReplayResult struct {
	Repo             string            `json:"repo,omitempty"`
	Ref              string            `json:"ref,omitempty"`
	MAWindow         int               `json:"ma_window,omitempty"`
	Points           []ReplayPoint     `json:"points"`
	TotalAdded       int               `json:"total_added"`
	TotalDeleted     int               `json:"total_deleted"`
	TotalDelPct      int               `json:"total_del_pct"`
	PeakProdLOC      int               `json:"peak_prod_loc,omitempty"`
	PeakVel          float64           `json:"peak_vel,omitempty"`
	PeakAccel        float64           `json:"peak_accel,omitempty"`
	EndVel           float64           `json:"end_vel,omitempty"`
	EndAccel         float64           `json:"end_accel,omitempty"`
	EndMADelPct      float64           `json:"end_ma_del_pct,omitempty"`
	BloatAlert       bool              `json:"bloat_alert"`
	AlertReason      string            `json:"alert_reason,omitempty"`
	Check            string            `json:"check,omitempty"`
	WindowRuleCounts map[string]int    `json:"window_rule_counts,omitempty"`
	AlertCheckpoints int               `json:"alert_checkpoints,omitempty"`
	FirstAlert       *ReplayFirstAlert `json:"first_alert,omitempty"`
}

type ScanInput struct {
	Format     string
	Label      string
	Report     model.Report
	Violations []model.Violation
	Config     config.Config
	FailOnWarn bool
}

type DiffInput struct {
	Format     string
	BaseRef    string
	HeadRef    string
	BaseReport model.Report
	HeadReport model.Report
	Violations []model.Violation
	FailOnWarn bool
}

func Scan(w io.Writer, in ScanInput) error {
	format := in.Format
	label := in.Label
	rep := in.Report
	viols := in.Violations
	cfg := in.Config
	failOnWarn := in.FailOnWarn
	errors, warnings := model.CountBySeverity(viols)
	pass := !model.ShouldFail(viols, failOnWarn)
	switch resolveFormat(w, format) {
	case "pretty":
		return renderScanPretty(w, in, prettyColor(format))
	case "json":
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(struct {
			Target     string            `json:"target"`
			Pass       bool              `json:"pass"`
			Errors     int               `json:"errors"`
			Warnings   int               `json:"warnings"`
			Report     model.Report      `json:"report"`
			Violations []model.Violation `json:"violations"`
		}{
			Target:     label,
			Pass:       pass,
			Errors:     errors,
			Warnings:   warnings,
			Report:     rep,
			Violations: viols,
		})
	case "agent":
		renderAgentList(w, fmt.Sprintf("scan %s", label), "ratchet scan .", viols, failOnWarn)
		return nil
	case "github":
		renderGitHub(w, fmt.Sprintf("scan %s", label), "ratchet scan .", viols, failOnWarn)
		return nil
	}

	var langParts []string
	for _, l := range []model.Lang{model.LangGo, model.LangTS, model.LangPy, model.LangGD, model.LangCPP} {
		if n := rep.ProdLOCByLang[l]; n > 0 {
			langParts = append(langParts, fmt.Sprintf("%s=%d", l, n))
		}
	}
	langStr := ""
	if len(langParts) > 0 {
		langStr = " (" + strings.Join(langParts, " ") + ")"
	}
	fmt.Fprintf(w, "== ratchet scan: %s ==\n", label)
	fmt.Fprintf(w, "files: %d | prod LOC: %d%s | test LOC: %d | dirs: %d\n",
		rep.FileCount, rep.ProdLOC, langStr, rep.TestLOC, len(rep.AllDirs))
	renderFuncTail(w, rep.FuncTail)

	if len(rep.CmdBins) > 0 {
		var over []string
		for _, bin := range rep.OverCapCmdBins(cfg.Caps.CmdLOC) {
			over = append(over, fmt.Sprintf("%s=%d", bin, rep.CmdBins[bin]))
		}
		sort.Strings(over)
		if len(over) > 0 {
			fmt.Fprintf(w, "\n[cmd-loc > %d] %s\n", cfg.Caps.CmdLOC, strings.Join(over, ", "))
		}
	}
	if len(rep.BigFiles) > 0 {
		fmt.Fprintf(w, "\n[file-loc > %d] (%d)\n", cfg.Caps.FileLOC, len(rep.BigFiles))
		limit := min(len(rep.BigFiles), 15)
		for _, bf := range rep.BigFiles[:limit] {
			fmt.Fprintf(w, "  %-52s %5d LOC (%s)\n", bf.Path, bf.LOC, bf.Lang)
		}
		if len(rep.BigFiles) > limit {
			fmt.Fprintf(w, "  ... +%d more\n", len(rep.BigFiles)-limit)
		}
	}
	if len(rep.GodTypes) > 0 {
		fmt.Fprintf(w, "\n[god-types] (%d)\n", len(rep.GodTypes))
		limit := min(len(rep.GodTypes), 15)
		for _, g := range rep.GodTypes[:limit] {
			tag := string(g.Lang)
			if g.IsMain {
				tag = "cmd"
			}
			fmt.Fprintf(w, "  %-52s %3dm  %2df  %5d LOC  (%s)\n", trimKey(g.Key), g.Methods, g.Files, g.LOC, tag)
		}
		if len(rep.GodTypes) > limit {
			fmt.Fprintf(w, "  ... +%d more\n", len(rep.GodTypes)-limit)
		}
	}
	if len(rep.TestOnlyTypes) > 0 {
		fmt.Fprintf(w, "\n[test-only-prod] (%d)\n", len(rep.TestOnlyTypes))
		for _, t := range rep.TestOnlyTypes {
			fmt.Fprintf(w, "  %-52s prodRefs=0 testRefs=%d (%d LOC, %s)\n", trimKey(t.Key), t.TestRefs, t.LOC, t.Lang)
		}
	}
	if len(rep.Parallels) > 0 {
		fmt.Fprintf(w, "\n[parallel-impl] (%d)\n", len(rep.Parallels))
		for _, p := range rep.Parallels {
			fmt.Fprintf(w, "  %-32s %s (%d LOC, prod=%d) <-> %s (%d LOC, prod=%d) shared=%d\n",
				p.Dir, p.A, p.ALOC, p.AProdRef, p.B, p.BLOC, p.BProdRef, p.Shared)
		}
	}
	if len(rep.UnwiredPkgs) > 0 {
		fmt.Fprintf(w, "\n[unwired-pkg] (%d)\n", len(rep.UnwiredPkgs))
		for _, u := range rep.UnwiredPkgs {
			fmt.Fprintf(w, "  %s\n", u)
		}
	}
	if len(rep.ForbiddenImports) > 0 {
		fmt.Fprintf(w, "\n[forbid-import] (%d)\n", len(rep.ForbiddenImports))
		for _, fi := range rep.ForbiddenImports {
			fmt.Fprintf(w, "  %s -> %s (%s)\n", fi.From, fi.Import, fi.Rule)
		}
	}

	var protectViols []model.Violation
	for _, v := range viols {
		if strings.HasPrefix(v.Rule, "protect-") {
			protectViols = append(protectViols, v)
		}
	}
	if len(protectViols) > 0 {
		fmt.Fprintf(w, "\n[protect] (%d)\n", len(protectViols))
		for _, v := range protectViols {
			fmt.Fprintf(w, "  [%s] %s\n", v.Rule, v.Message)
		}
	}
	renderQualitySection(w, viols)

	fmt.Fprintf(w, "\n%s\n", scanOutcomeLine(viols, failOnWarn))
	return nil
}

func Diff(w io.Writer, in DiffInput) error {
	format := in.Format
	baseRef := in.BaseRef
	headRef := in.HeadRef
	baseRep := in.BaseReport
	headRep := in.HeadReport
	viols := in.Violations
	failOnWarn := in.FailOnWarn
	reverify := fmt.Sprintf("ratchet diff --base %s", baseRef)
	errors, warnings := model.CountBySeverity(viols)
	pass := !model.ShouldFail(viols, failOnWarn)
	switch resolveFormat(w, format) {
	case "pretty":
		return renderDiffPretty(w, in, prettyColor(format))
	case "json":
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(struct {
			Base       string            `json:"base"`
			Head       string            `json:"head"`
			Pass       bool              `json:"pass"`
			Errors     int               `json:"errors"`
			Warnings   int               `json:"warnings"`
			ProdLOC    [2]int            `json:"prod_loc"`
			Violations []model.Violation `json:"violations"`
		}{
			Base:       baseRef,
			Head:       headRef,
			Pass:       pass,
			Errors:     errors,
			Warnings:   warnings,
			ProdLOC:    [2]int{baseRep.ProdLOC, headRep.ProdLOC},
			Violations: viols,
		})
	case "agent":
		renderAgentList(w, fmt.Sprintf("%s -> %s", baseRef, headRef), reverify, viols, failOnWarn)
		return nil
	case "github":
		renderGitHub(w, fmt.Sprintf("%s -> %s", baseRef, headRef), reverify, viols, failOnWarn)
		return nil
	}

	fmt.Fprintf(w, "== ratchet diff: %s -> %s ==\n", baseRef, headRef)
	fmt.Fprintf(w, "prod LOC: %d -> %d (%+d) | dirs: %d -> %d (%+d)\n",
		baseRep.ProdLOC, headRep.ProdLOC, headRep.ProdLOC-baseRep.ProdLOC,
		len(baseRep.AllDirs), len(headRep.AllDirs), len(headRep.AllDirs)-len(baseRep.AllDirs))
	fmt.Fprintln(w, diffOutcomeLine(viols, failOnWarn, "PASS: no architectural regression", "FAIL: %d regression(s):"))
	renderViolationsText(w, viols)
	return nil
}

func formatRuleCounts(m map[string]int) string {
	if len(m) == 0 {
		return "-"
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%d", k, m[k]))
	}
	return strings.Join(parts, ",")
}

func Replay(w io.Writer, format string, res ReplayResult) error {
	switch resolveFormat(w, format) {
	case "pretty":
		return renderReplayPretty(w, res, prettyColor(format))
	case "json":
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(res)
	case "html":
		return RenderReplayHTML(w, res)
	}

	if res.Check == "window" {
		fmt.Fprintf(w, "%-4s %-10s %-8s %7s %4s %17s %7s %7s %7s %-6s %-8s %3s %s\n",
			"#", "DATE", "SHA", "PRODLOC", "DIRS", "ADD/DEL (DEL%)", "VEL/C", "MA", "ACC", "STATUS", "BASE", "WIN", "ALERTS")
		for i, p := range res.Points {
			ad := "-"
			if p.Added > 0 || p.Deleted > 0 {
				ad = fmt.Sprintf("+%d/-%d (%d%%)", p.Added, p.Deleted, p.DelPct)
			}
			velS := "-"
			maS := "-"
			accS := "-"
			if i > 0 {
				velS = fmt.Sprintf("%.1f", p.VelPerCommit)
				maS = fmt.Sprintf("%.1f", p.MAVel)
			}
			if i >= 2 {
				accS = fmt.Sprintf("%+.1f", p.Accel)
			}
			base := p.BaseSHA
			if base == "" {
				base = "-"
			}
			fmt.Fprintf(w, "%-4d %-10s %-8s %7d %4d %17s %7s %7s %7s %-6s %-8s %3d %s\n",
				p.Index, p.Date, p.SHA, p.ProdLOC, p.Dirs, ad, velS, maS, accS, p.Status, base, p.WinCommits, formatRuleCounts(p.AlertRules))
		}
		fmt.Fprintf(w, "window total: +%d / -%d prod LOC (%d%% deletion)\n", res.TotalAdded, res.TotalDeleted, res.TotalDelPct)
		fmt.Fprintf(w, "trend: peak_vel=%.1f peak_accel=%+.1f end_vel=%.1f end_ma_del=%.1f%%\n",
			res.PeakVel, res.PeakAccel, res.EndVel, res.EndMADelPct)
		fmt.Fprintf(w, "window check: %d/%d checkpoints alerted\n", res.AlertCheckpoints, len(res.Points))
		if len(res.WindowRuleCounts) > 0 {
			fmt.Fprintf(w, "alert rules: %s\n", formatRuleCounts(res.WindowRuleCounts))
		}
		if res.FirstAlert != nil {
			fmt.Fprintf(w, "first alert: #%d %s %s (%s)\n",
				res.FirstAlert.Index, res.FirstAlert.Date, res.FirstAlert.SHA, formatRuleCounts(res.FirstAlert.Rules))
		}
		if res.BloatAlert {
			fmt.Fprintf(w, "ALERT: %s\n", res.AlertReason)
		}
		return nil
	}

	fmt.Fprintf(w, "%-4s %-10s %-8s %7s %4s %17s %7s %7s %7s %6s %4s %4s %4s %4s %4s\n",
		"#", "DATE", "SHA", "PRODLOC", "DIRS", "ADD/DEL (DEL%)", "VEL/C", "MA", "ACC", "MAXCMD", "BIGF", "GOD", "TONL", "PARA", "UNWR")
	for i, p := range res.Points {
		ad := "-"
		if p.Added > 0 || p.Deleted > 0 {
			ad = fmt.Sprintf("+%d/-%d (%d%%)", p.Added, p.Deleted, p.DelPct)
		}
		velS := "-"
		maS := "-"
		accS := "-"
		if i > 0 {
			velS = fmt.Sprintf("%.1f", p.VelPerCommit)
			maS = fmt.Sprintf("%.1f", p.MAVel)
		}
		if i >= 2 {
			accS = fmt.Sprintf("%+.1f", p.Accel)
		}
		fmt.Fprintf(w, "%-4d %-10s %-8s %7d %4d %17s %7s %7s %7s %6d %4d %4d %4d %4d %4d\n",
			p.Index, p.Date, p.SHA, p.ProdLOC, p.Dirs, ad, velS, maS, accS, p.MaxCmdLOC, p.BigFiles, p.GodTypes, p.TestOnly, p.Parallels, p.Unwired)
	}
	fmt.Fprintf(w, "window total: +%d / -%d prod LOC (%d%% deletion)\n", res.TotalAdded, res.TotalDeleted, res.TotalDelPct)
	fmt.Fprintf(w, "trend: peak_vel=%.1f peak_accel=%+.1f end_vel=%.1f end_ma_del=%.1f%%\n",
		res.PeakVel, res.PeakAccel, res.EndVel, res.EndMADelPct)
	if res.BloatAlert {
		fmt.Fprintf(w, "ALERT: %s\n", res.AlertReason)
	}
	return nil
}

func Window(w io.Writer, format string, rep analyze.WindowReport, failOnWarn bool) error {
	scope := fmt.Sprintf("last %d merges (%s..%s)", rep.Commits, rep.BaseSHA, rep.HeadSHA)
	reverify := fmt.Sprintf("ratchet window --commits %d", rep.Commits)
	if rep.Since != "" {
		scope = fmt.Sprintf("last %s / %d merges (%s..%s)", rep.Since, rep.Commits, rep.BaseSHA, rep.HeadSHA)
		if rep.RequestedCommits > 0 {
			reverify = fmt.Sprintf("ratchet window --since %s --commits %d", rep.Since, rep.RequestedCommits)
		} else {
			reverify = fmt.Sprintf("ratchet window --since %s", rep.Since)
		}
	}
	errors, warnings := model.CountBySeverity(rep.Violations)
	pass := !model.ShouldFail(rep.Violations, failOnWarn)
	switch resolveFormat(w, format) {
	case "pretty":
		return renderWindowPretty(w, scope, rep, failOnWarn, prettyColor(format))
	case "json":
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(struct {
			Pass     bool                 `json:"pass"`
			Errors   int                  `json:"errors"`
			Warnings int                  `json:"warnings"`
			Window   analyze.WindowReport `json:"window"`
		}{
			Pass:     pass,
			Errors:   errors,
			Warnings: warnings,
			Window:   rep,
		})
	case "agent":
		renderAgentList(w, scope, reverify, rep.Violations, failOnWarn)
		if rep.PRNote != "" {
			fmt.Fprintf(w, "note: %s\n", rep.PRNote)
		}
		return nil
	case "github":
		renderGitHub(w, scope, reverify, rep.Violations, failOnWarn)
		if rep.PRNote != "" {
			fmt.Fprintf(w, "note: %s\n", rep.PRNote)
			appendStepSummaryNote(rep.PRNote)
		}
		return nil
	}

	fmt.Fprintf(w, "== ratchet window: %s ==\n", scope)
	fmt.Fprintf(w, "prod LOC: %d -> %d (%+d) | +%d / -%d (%d%% deletion) | dirs: +%d / -%d\n",
		rep.ProdLOCBase, rep.ProdLOCHead, rep.ProdLOCHead-rep.ProdLOCBase,
		rep.Added, rep.Deleted, rep.DelPct, len(rep.NewDirs), len(rep.DeletedDirs))
	fmt.Fprintln(w, diffOutcomeLine(rep.Violations, failOnWarn, "PASS: no cumulative bloat alert", "FAIL: %d cumulative alert(s):"))
	if rep.PRNote != "" {
		fmt.Fprintf(w, "note: %s\n", rep.PRNote)
	}
	renderViolationsText(w, rep.Violations)
	return nil
}

func trimKey(k string) string {
	if len(k) <= 52 {
		return k
	}
	parts := strings.Split(k, "/")
	if len(parts) > 2 {
		return ".../" + strings.Join(parts[len(parts)-2:], "/")
	}
	return k
}
