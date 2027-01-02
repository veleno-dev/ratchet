package analyze

import (
	"strings"
	"testing"

	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
)

func TestMatchContractPath_Cases(t *testing.T) {
	cases := []struct {
		name    string
		pattern string
		file    string
		want    bool
	}{
		{name: "exact", pattern: "api/openapi.yaml", file: "api/openapi.yaml", want: true},
		{name: "dir prefix", pattern: "migrations", file: "migrations/001.sql", want: true},
		{name: "dir prefix trailing slash", pattern: "migrations/", file: "migrations/sub/002.sql", want: true},
		{name: "dir prefix mismatch", pattern: "migrations", file: "migrations_old/001.sql", want: false},
		{name: "glob double star", pattern: "internal/api/**", file: "internal/api/v1/handler.go", want: true},
		{name: "glob miss", pattern: "internal/api/*.go", file: "internal/api/v1/handler.go", want: false},
		{name: "leading dot slash", pattern: "./docs", file: "./docs/guide.md", want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := MatchContractPath(tc.pattern, tc.file); got != tc.want {
				t.Fatalf("MatchContractPath(%q, %q) = %v, want %v", tc.pattern, tc.file, got, tc.want)
			}
		})
	}
}

func TestEvaluateContracts_SyncGroup(t *testing.T) {
	cfg := config.Default()
	cfg.MustBeInSync = []config.SyncGroupRule{
		{Paths: []string{"api/spec.yaml", "internal/api"}, Reason: "keep aligned"},
	}

	t.Run("one changed triggers error", func(t *testing.T) {
		viols := EvaluateContracts(ContractDiffInput{ChangedFiles: []string{"api/spec.yaml"}}, cfg)
		if len(viols) != 1 {
			t.Fatalf("got %d violations, want 1", len(viols))
		}
		if viols[0].Rule != "must-be-in-sync" || viols[0].Severity != model.SeverityError {
			t.Fatalf("unexpected violation: %+v", viols[0])
		}
	})

	t.Run("peer changed triggers warn", func(t *testing.T) {
		viols := EvaluateContracts(ContractDiffInput{ChangedFiles: []string{"internal/api/server.go"}}, cfg)
		if len(viols) != 1 || viols[0].File != "internal/api/server.go" {
			t.Fatalf("unexpected violations: %+v", viols)
		}
	})

	t.Run("both changed passes", func(t *testing.T) {
		viols := EvaluateContracts(ContractDiffInput{ChangedFiles: []string{"api/spec.yaml", "internal/api/server.go"}}, cfg)
		if len(viols) != 0 {
			t.Fatalf("got %d violations, want 0: %+v", len(viols), viols)
		}
	})

	t.Run("off mode skips", func(t *testing.T) {
		offCfg := cfg
		offCfg.MustBeInSync = []config.SyncGroupRule{{Paths: []string{"api/spec.yaml", "internal/api"}, Mode: "off"}}
		if viols := EvaluateContracts(ContractDiffInput{ChangedFiles: []string{"api/spec.yaml"}}, offCfg); len(viols) != 0 {
			t.Fatalf("expected 0 violations in off mode, got %+v", viols)
		}
	})
}

func TestEvaluateContracts_ChangedWith(t *testing.T) {
	cfg := config.Default()
	cfg.ChangedWith = []config.ChangedWithRule{
		{When: "internal/schema", Expect: "migrations", Mode: "error"},
	}

	t.Run("when only triggers", func(t *testing.T) {
		viols := EvaluateContracts(ContractDiffInput{ChangedFiles: []string{"internal/schema/user.go"}}, cfg)
		if len(viols) != 1 || viols[0].Rule != "changed-with" || viols[0].Severity != model.SeverityError {
			t.Fatalf("unexpected violations: %+v", viols)
		}
	})

	t.Run("expect only passes", func(t *testing.T) {
		viols := EvaluateContracts(ContractDiffInput{ChangedFiles: []string{"migrations/001.sql"}}, cfg)
		if len(viols) != 0 {
			t.Fatalf("got %d violations on expect-only change, want 0", len(viols))
		}
	})

	t.Run("both pass", func(t *testing.T) {
		viols := EvaluateContracts(ContractDiffInput{ChangedFiles: []string{"internal/schema/user.go", "migrations/001.sql"}}, cfg)
		if len(viols) != 0 {
			t.Fatalf("got %d violations, want 0", len(viols))
		}
	})
}

func TestEvaluateContracts_AppendOnly(t *testing.T) {
	cfg := config.Default()
	cfg.AppendOnly = []config.AppendOnlyRule{{Path: "log/**"}}

	cases := []struct {
		name     string
		pair     AppendFilePair
		wantLen  int
		wantLine int
	}{
		{
			name:    "new file skipped",
			pair:    AppendFilePair{Head: []byte("entry\n"), ExistedInBase: false, ExistsInHead: true},
			wantLen: 0,
		},
		{
			name:    "pure append passes",
			pair:    AppendFilePair{Base: []byte("a\nb\n"), Head: []byte("a\nb\nc\n"), ExistedInBase: true, ExistsInHead: true},
			wantLen: 0,
		},
		{
			name:     "modified existing line fails",
			pair:     AppendFilePair{Base: []byte("a\nb\nc\n"), Head: []byte("a\nX\nc\n"), ExistedInBase: true, ExistsInHead: true},
			wantLen:  1,
			wantLine: 2,
		},
		{
			name:    "deleted file fails",
			pair:    AppendFilePair{Base: []byte("a\n"), ExistedInBase: true, ExistsInHead: false},
			wantLen: 1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := ContractDiffInput{
				ChangedFiles: []string{"log/events.txt"},
				AppendFiles:  map[string]AppendFilePair{"log/events.txt": tc.pair},
			}
			viols := EvaluateContracts(in, cfg)
			if len(viols) != tc.wantLen {
				t.Fatalf("got %d violations (%+v), want %d", len(viols), viols, tc.wantLen)
			}
			if tc.wantLen == 1 {
				if viols[0].Severity != model.SeverityError {
					t.Fatalf("severity = %q, want error", viols[0].Severity)
				}
				if viols[0].Line != tc.wantLine {
					t.Fatalf("line = %d, want %d", viols[0].Line, tc.wantLine)
				}
			}
		})
	}
}

func TestEvaluateContracts_Waiver(t *testing.T) {
	cfg := config.Default()
	cfg.AppendOnly = []config.AppendOnlyRule{{Path: "log/events.txt"}}
	cfg.Waivers = []config.Waiver{{Rule: "append-only", Target: "log/events.txt", Reason: "compacted"}}
	in := ContractDiffInput{
		ChangedFiles: []string{"log/events.txt"},
		AppendFiles: map[string]AppendFilePair{
			"log/events.txt": {Base: []byte("old"), Head: []byte("new"), ExistedInBase: true, ExistsInHead: true},
		},
	}
	if viols := EvaluateContracts(in, cfg); len(viols) != 0 {
		t.Fatalf("expected waived violation to be suppressed, got %+v", viols)
	}
}

func TestApplyBless_SuppressAndStale(t *testing.T) {
	cfg := config.Default()
	cfg.Bless = []config.BlessOverride{
		{Rule: "must-be-in-sync", Target: "api/*", Commit: "ABCDEF1", Reason: "head match"},
		{Rule: "changed-with", Target: "a -> b", Commit: "1234567", Reason: "parent match"},
		{Rule: "file-loc", Target: "old.go", Commit: "deadbee", Reason: "stale entry"},
	}
	viols := []model.Violation{
		{Rule: "must-be-in-sync", Target: "api/spec.yaml"},
		{Rule: "changed-with", Target: "a -> b"},
		{Rule: "append-only", Target: "log/x.txt"},
		{Rule: "file-loc", Target: "big.go"},
	}
	out := ApplyBless(viols, cfg, BlessContext{
		HeadSHA:      "abcdef1234567890",
		ParentSHA:    "1234567890abcdef",
		TrailerBless: []config.BlessOverride{{Rule: "append-only", Target: "log/*", Reason: "migration fix"}},
	})
	if len(out) != 2 {
		t.Fatalf("got %d violations (%+v), want 2", len(out), out)
	}
	if out[0].Rule != "file-loc" || out[0].Target != "big.go" {
		t.Fatalf("expected unblessed file-loc first, got %+v", out[0])
	}
	if out[1].Rule != "stale-bless" || out[1].Severity != model.SeverityError {
		t.Fatalf("expected stale-bless error second, got %+v", out[1])
	}
}

func TestApplyBless_EmptyHeadSkipsStale(t *testing.T) {
	cfg := config.Default()
	cfg.Bless = []config.BlessOverride{
		{Rule: "file-loc", Target: "old.go", Commit: "deadbee", Reason: "stale"},
	}
	out := ApplyBless(nil, cfg, BlessContext{})
	if len(out) != 0 {
		t.Fatalf("expected 0 stale warnings when HeadSHA is empty, got %+v", out)
	}
}

func TestApplyBless_StaleRootCommitOmitsParent(t *testing.T) {
	cfg := config.Default()
	cfg.Bless = []config.BlessOverride{
		{Rule: "file-loc", Target: "old.go", Commit: "deadbee", Reason: "stale"},
	}
	out := ApplyBless(nil, cfg, BlessContext{HeadSHA: "abcdef1234567890"})
	if len(out) != 1 || out[0].Rule != "stale-bless" {
		t.Fatalf("expected 1 stale-bless violation, got %+v", out)
	}
	if strings.Contains(out[0].Message, "or parent") {
		t.Fatalf("root commit stale message should omit 'or parent': %q", out[0].Message)
	}
	if !strings.Contains(out[0].Message, "does not match head abcdef1") {
		t.Fatalf("unexpected stale message: %q", out[0].Message)
	}

	withParent := ApplyBless(nil, cfg, BlessContext{HeadSHA: "abcdef1234567890", ParentSHA: "1234567890abcdef"})
	if len(withParent) != 1 || !strings.Contains(withParent[0].Message, "or parent 1234567") {
		t.Fatalf("expected parent SHA in stale message, got %+v", withParent)
	}
}
