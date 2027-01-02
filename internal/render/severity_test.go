package render

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/veleno-dev/ratchet/internal/analyze"
	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
)

func TestGitHub_AnnotationsAndSummary(t *testing.T) {
	summaryFile := filepath.Join(t.TempDir(), "summary.md")
	t.Setenv("GITHUB_STEP_SUMMARY", summaryFile)

	viols := []model.Violation{
		{
			Rule:     "file-loc",
			Severity: model.SeverityError,
			File:     "internal/a/big.go",
			Line:     0,
			Message:  "file too large",
			Fix:      "split file",
		},
		{
			Rule:     "forbidden-suffix",
			Severity: model.SeverityWarn,
			File:     "internal/a/types.go",
			Line:     12,
			Message:  "avoid Iface suffix",
			Fix:      "rename type",
		},
	}

	var buf bytes.Buffer
	if err := Scan(&buf, ScanInput{Format: "github", Label: "repo", Violations: viols, Config: config.Default()}); err != nil {
		t.Fatalf("Scan github: %v", err)
	}
	out := buf.String()
	wantErr := "::error file=internal/a/big.go,title=ratchet/file-loc::file too large | FIX: split file"
	wantWarn := "::warning file=internal/a/types.go,line=12,title=ratchet/forbidden-suffix::avoid Iface suffix | FIX: rename type"
	if !strings.Contains(out, wantErr) {
		t.Errorf("missing error annotation %q in:\n%s", wantErr, out)
	}
	if !strings.Contains(out, wantWarn) {
		t.Errorf("missing warning annotation %q in:\n%s", wantWarn, out)
	}
	if strings.Contains(out, "file=internal/a/big.go,line=") {
		t.Errorf("expected line= omitted when Line==0:\n%s", out)
	}

	summaryBytes, err := os.ReadFile(summaryFile)
	if err != nil {
		t.Fatalf("read summary: %v", err)
	}
	summary := string(summaryBytes)
	for _, want := range []string{
		"FAIL — 1 error(s), 1 warning(s)",
		"#### Errors (1)",
		"`[file-loc]`",
		"#### Warnings (1)",
		"`[forbidden-suffix]`",
	} {
		if !strings.Contains(summary, want) {
			t.Errorf("summary missing %q:\n%s", want, summary)
		}
	}
}

func TestRender_WarnSeverity(t *testing.T) {
	warnOnly := []model.Violation{
		{
			Rule:     "func-params",
			Severity: model.SeverityWarn,
			File:     "internal/a/a.go",
			Line:     7,
			Message:  "too many params",
		},
	}
	tests := []struct {
		name       string
		failOnWarn bool
		wantPass   bool
		wantText   string
		wantAgent  string
	}{
		{
			name:       "warn-only passes by default",
			failOnWarn: false,
			wantPass:   true,
			wantText:   "PASS (1 warning(s))",
			wantAgent:  "RATCHET PASS (1 warning(s)",
		},
		{
			name:       "fail-on-warn fails on warnings",
			failOnWarn: true,
			wantPass:   false,
			wantText:   "FAIL: 1 warning(s) (--fail-on-warn)",
			wantAgent:  "RATCHET FAIL (1 warning(s)",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var scanText, diffText, winText, agentBuf bytes.Buffer
			var scanJSON, diffJSON, winJSON bytes.Buffer

			rep := model.Report{}
			wrep := analyze.WindowReport{BaseSHA: "aaa", HeadSHA: "bbb", Commits: 2, Violations: warnOnly}

			if err := Scan(&scanText, ScanInput{Format: "text", Label: ".", Report: rep, Violations: warnOnly, Config: config.Default(), FailOnWarn: tc.failOnWarn}); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(scanText.String(), tc.wantText) || !strings.Contains(scanText.String(), "[WARN]") || !strings.Contains(scanText.String(), "internal/a/a.go:7: too many params") {
				t.Errorf("scan text mismatch:\n%s", scanText.String())
			}

			if err := Diff(&diffText, DiffInput{Format: "text", BaseRef: "base", HeadRef: "head", BaseReport: rep, HeadReport: rep, Violations: warnOnly, FailOnWarn: tc.failOnWarn}); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(diffText.String(), tc.wantText) || !strings.Contains(diffText.String(), "[WARN]") || !strings.Contains(diffText.String(), "internal/a/a.go:7: too many params") {
				t.Errorf("diff text mismatch:\n%s", diffText.String())
			}

			if err := Window(&winText, WindowInput{Format: "text", Report: wrep, FailOnWarn: tc.failOnWarn}); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(winText.String(), tc.wantText) || !strings.Contains(winText.String(), "[WARN]") {
				t.Errorf("window text mismatch:\n%s", winText.String())
			}

			if err := Diff(&agentBuf, DiffInput{Format: "agent", BaseRef: "base", HeadRef: "head", BaseReport: rep, HeadReport: rep, Violations: warnOnly, FailOnWarn: tc.failOnWarn}); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(agentBuf.String(), tc.wantAgent) || !strings.Contains(agentBuf.String(), "[WARN]") || !strings.Contains(agentBuf.String(), "internal/a/a.go:7: too many params") {
				t.Errorf("agent text mismatch:\n%s", agentBuf.String())
			}

			for _, entry := range []struct {
				name string
				buf  *bytes.Buffer
				run  func() error
			}{
				{"scan", &scanJSON, func() error {
					return Scan(&scanJSON, ScanInput{Format: "json", Label: ".", Report: rep, Violations: warnOnly, Config: config.Default(), FailOnWarn: tc.failOnWarn})
				}},
				{"diff", &diffJSON, func() error {
					return Diff(&diffJSON, DiffInput{Format: "json", BaseRef: "base", HeadRef: "head", BaseReport: rep, HeadReport: rep, Violations: warnOnly, FailOnWarn: tc.failOnWarn})
				}},
				{"window", &winJSON, func() error {
					return Window(&winJSON, WindowInput{Format: "json", Report: wrep, FailOnWarn: tc.failOnWarn})
				}},
			} {
				if err := entry.run(); err != nil {
					t.Fatal(err)
				}
				var got struct {
					Pass     bool `json:"pass"`
					Errors   int  `json:"errors"`
					Warnings int  `json:"warnings"`
				}
				if err := json.Unmarshal(entry.buf.Bytes(), &got); err != nil {
					t.Fatalf("%s json unmarshal: %v", entry.name, err)
				}
				if got.Pass != tc.wantPass || got.Errors != 0 || got.Warnings != 1 {
					t.Errorf("%s json = %+v, want pass=%v errors=0 warnings=1", entry.name, got, tc.wantPass)
				}
			}
		})
	}
}

func TestScan_FuncTailAndQualitySection(t *testing.T) {
	rep := model.Report{
		FuncTail: model.FuncTailStats{Count: 25, P50: 12, P95: 40, P99: 65, Max: 88},
	}
	viols := []model.Violation{
		{Rule: "code-golf", Severity: model.SeverityWarn, Message: "avoid map[bool] hack"},
		{Rule: "func-tail", Severity: model.SeverityError, Message: "p95 grew 30 -> 40"},
	}

	var buf bytes.Buffer
	if err := Scan(&buf, ScanInput{Format: "text", Label: ".", Report: rep, Violations: viols, Config: config.Default()}); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{
		"func LOC: p50=12 p95=40 p99=65 max=88 (n=25)",
		"[quality] (2)",
		"[WARN] [code-golf] avoid map[bool] hack",
		"[FAIL] [func-tail] p95 grew 30 -> 40",
		"FAIL: 1 error(s), 1 warning(s)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("scan text missing %q:\n%s", want, out)
		}
	}

	var empty bytes.Buffer
	if err := Scan(&empty, ScanInput{Format: "text", Label: ".", Config: config.Default()}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(empty.String(), "func LOC:") || strings.Contains(empty.String(), "[quality]") {
		t.Errorf("unexpected tail/quality sections when empty:\n%s", empty.String())
	}
}
