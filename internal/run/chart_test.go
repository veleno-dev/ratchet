package run

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestChart_MissingPaths(t *testing.T) {
	var buf bytes.Buffer
	err := Chart(&buf, "", nil)
	if err == nil {
		t.Fatal("expected error for missing paths")
	}
	if !strings.Contains(err.Error(), "at least one replay JSON file") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestChart_ValidReplayJSON(t *testing.T) {
	dir := t.TempDir()
	inputPath := filepath.Join(dir, "sample-repo.json")
	payload := `{
		"ref": "HEAD",
		"points": [
			{"commit": "aaa111", "date": "2027-01-01", "prod_loc": 100},
			{"commit": "bbb222", "date": "2027-01-02", "prod_loc": 120}
		]
	}`
	if err := os.WriteFile(inputPath, []byte(payload), 0o600); err != nil {
		t.Fatalf("write replay json: %v", err)
	}

	var buf bytes.Buffer
	if err := Chart(&buf, "", []string{inputPath}); err != nil {
		t.Fatalf("Chart stdout: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "<html") {
		t.Fatalf("expected HTML output, got %q", out[:min(len(out), 80)])
	}
	if !strings.Contains(out, "sample-repo") {
		t.Fatalf("expected fallback repo label from filename")
	}

	outPath := filepath.Join(dir, "chart.html")
	if err := Chart(&bytes.Buffer{}, outPath, []string{inputPath}); err != nil {
		t.Fatalf("Chart outPath: %v", err)
	}
	fileData, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read chart file: %v", err)
	}
	if !strings.Contains(string(fileData), "<html") {
		t.Fatalf("expected HTML in output file")
	}
}
