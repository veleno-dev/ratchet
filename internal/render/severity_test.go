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
			Severity: model.SeverityError,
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
	wantFile := "::error file=internal/a/big.go,title=ratchet/file-loc::file too large | FIX: split file"
	wantLine := "::error file=internal/a/types.go,line=12,title=ratchet/forbidden-suffix::avoid Iface suffix | FIX: rename type"
	if !strings.Contains(out, wantFile) || !strings.Contains(out, wantLine) {
		t.Errorf("missing expected error annotations in:\n%s", out)
	}
	if strings.Contains(out, "file=internal/a/big.go,line=") || strings.Contains(out, "::warning") {
		t.Errorf("unexpected annotation format:\n%s", out)
	}

	summaryBytes, err := os.ReadFile(summaryFile)
	if err != nil {
		t.Fatalf("read summary: %v", err)
	}
	summary := string(summaryBytes)
	for _, want := range []string{
		"FAIL — 2 error(s)",
		"#### Errors (2)",
		"`[file-loc]`",
		"`[forbidden-suffix]`",
	} {
		if !strings.Contains(summary, want) {
			t.Errorf("summary missing %q:\n%s", want, summary)
		}
	}
}

func TestRender_BinaryFailAcrossFormats(t *testing.T) {
	viols := []model.Violation{
		{
			Rule:     "func-params",
			Severity: model.SeverityError,
			File:     "internal/a/a.go",
			Line:     7,
			Message:  "excess params",
		},
	}
	rep := model.Report{}
	wrep := analyze.WindowReport{BaseSHA: "aaa", HeadSHA: "bbb", Commits: 2, Violations: viols}

	var scanText, diffText, winText, agentBuf bytes.Buffer
	if err := Scan(&scanText, ScanInput{Format: "text", Label: ".", Report: rep, Violations: viols, Config: config.Default()}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(scanText.String(), "FAIL: 1 violation(s)") || !strings.Contains(scanText.String(), "[FAIL]") {
		t.Errorf("scan text mismatch:\n%s", scanText.String())
	}
	if err := Diff(&diffText, DiffInput{Format: "text", BaseRef: "base", HeadRef: "head", BaseReport: rep, HeadReport: rep, Violations: viols}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(diffText.String(), "FAIL: 1 regression(s):") || !strings.Contains(diffText.String(), "[FAIL]") {
		t.Errorf("diff text mismatch:\n%s", diffText.String())
	}
	if err := Window(&winText, WindowInput{Format: "text", Report: wrep}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(winText.String(), "FAIL: 1 cumulative alert(s):") || !strings.Contains(winText.String(), "[FAIL]") {
		t.Errorf("window text mismatch:\n%s", winText.String())
	}
	if err := Diff(&agentBuf, DiffInput{Format: "agent", BaseRef: "base", HeadRef: "head", BaseReport: rep, HeadReport: rep, Violations: viols}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(agentBuf.String(), "RATCHET FAIL (1 issue(s)") || !strings.Contains(agentBuf.String(), "[FAIL]") {
		t.Errorf("agent text mismatch:\n%s", agentBuf.String())
	}

	var scanJSON, diffJSON, winJSON bytes.Buffer
	for _, entry := range []struct {
		name string
		buf  *bytes.Buffer
		run  func() error
	}{
		{"scan", &scanJSON, func() error {
			return Scan(&scanJSON, ScanInput{Format: "json", Label: ".", Report: rep, Violations: viols, Config: config.Default()})
		}},
		{"diff", &diffJSON, func() error {
			return Diff(&diffJSON, DiffInput{Format: "json", BaseRef: "base", HeadRef: "head", BaseReport: rep, HeadReport: rep, Violations: viols})
		}},
		{"window", &winJSON, func() error {
			return Window(&winJSON, WindowInput{Format: "json", Report: wrep})
		}},
	} {
		if err := entry.run(); err != nil {
			t.Fatal(err)
		}
		var got struct {
			Pass   bool `json:"pass"`
			Errors int  `json:"errors"`
		}
		if err := json.Unmarshal(entry.buf.Bytes(), &got); err != nil {
			t.Fatalf("%s json unmarshal: %v", entry.name, err)
		}
		if got.Pass || got.Errors != 1 {
			t.Errorf("%s json = %+v, want pass=false errors=1", entry.name, got)
		}
	}
}
