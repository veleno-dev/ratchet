package ui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func initTestRepoAt(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	mustGit(t, dir, "init", "-b", "main")
	mustGit(t, dir, "config", "user.email", "test@example.com")
	mustGit(t, dir, "config", "user.name", "Tester")
	mustWriteFile(t, filepath.Join(dir, "go.mod"), "module example.com/demo\n\ngo 1.24\n")
	mustWriteFile(t, filepath.Join(dir, "main.go"), "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(\"v1\")\n}\n")
	mustGit(t, dir, "add", ".")
	mustGit(t, dir, "commit", "-m", "init")
	mustWriteFile(t, filepath.Join(dir, "main.go"), "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(\"v2\")\n}\n")
	mustGit(t, dir, "add", ".")
	mustGit(t, dir, "commit", "-m", "update")
	return dir
}

func initTestRepo(t *testing.T) string {
	t.Helper()
	return initTestRepoAt(t, t.TempDir())
}

func mustGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, string(out))
	}
}

func mustWriteFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func newTestRequest(method, target string) *http.Request {
	req := httptest.NewRequest(method, target, nil)
	req.Host = "127.0.0.1:4141"
	return req
}

func TestHandler_ServesAssetsAndEndpoints(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := initTestRepo(t)
	handler, err := NewHandler(Options{Dir: dir, Version: "0.11.0"})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}

	endpoints := []struct {
		name       string
		path       string
		wantSubstr string
	}{
		{name: "index", path: "/", wantSubstr: "ratchet"},
		{name: "styles", path: "/assets/styles.css", wantSubstr: "B612"},
		{name: "overview", path: "/api/overview", wantSubstr: "\"prod_loc\""},
		{name: "diff", path: "/api/diff?base=HEAD~1", wantSubstr: "\"base_ref\""},
		{name: "window", path: "/api/window?commits=5", wantSubstr: "\"has_history\""},
		{name: "waterfall", path: "/api/waterfall?step=1&limit=10", wantSubstr: "\"peak_loc\""},
		{name: "repos", path: "/api/repos", wantSubstr: "\"repos\""},
		{name: "rules", path: "/api/rules", wantSubstr: "\"digest\""},
		{name: "file", path: "/api/file?path=main.go&line=5", wantSubstr: "\"focus\":true"},
	}

	for _, tc := range endpoints {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, newTestRequest(http.MethodGet, tc.path))
			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s: status %d, body=%s", tc.path, rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), tc.wantSubstr) {
				t.Fatalf("GET %s: body missing %q", tc.path, tc.wantSubstr)
			}
		})
	}
}

func TestHandler_SecurityGuards(t *testing.T) {
	dir := initTestRepo(t)
	outside := filepath.Join(t.TempDir(), "secret.txt")
	mustWriteFile(t, outside, "top-secret\n")
	if err := os.Symlink(outside, filepath.Join(dir, "leak.go")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if err := os.Symlink(filepath.Join(dir, ".git", "config"), filepath.Join(dir, "gitcfg.go")); err != nil {
		t.Fatalf("symlink git config: %v", err)
	}

	handler, err := NewHandler(Options{Dir: dir, Version: "0.11.0"})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}

	t.Run("rejects_foreign_host", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/overview", nil)
		req.Host = "evil.example.com"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403, got %d", rec.Code)
		}
	})

	t.Run("rejects_empty_host", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/overview", nil)
		req.Host = ""
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403, got %d", rec.Code)
		}
	})

	t.Run("rejects_path_traversal", func(t *testing.T) {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, newTestRequest(http.MethodGet, "/api/file?path=../etc/passwd"))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", rec.Code)
		}
	})

	t.Run("rejects_symlink_escape", func(t *testing.T) {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, newTestRequest(http.MethodGet, "/api/file?path=leak.go"))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", rec.Code)
		}
	})

	t.Run("rejects_git_symlink", func(t *testing.T) {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, newTestRequest(http.MethodGet, "/api/file?path=gitcfg.go"))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", rec.Code)
		}
	})

	t.Run("rejects_flag_ref", func(t *testing.T) {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, newTestRequest(http.MethodGet, "/api/diff?base=--help"))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", rec.Code)
		}
	})
}

func TestOverview_PopulatesRepoMeta(t *testing.T) {
	dir := initTestRepo(t)
	handler, err := NewHandler(Options{Dir: dir, Version: "0.11.0"})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, newTestRequest(http.MethodGet, "/api/overview"))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	var resp OverviewResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !resp.Meta.IsGit || resp.Meta.Branch != "main" || resp.Meta.DefaultBase != "HEAD~1" {
		t.Fatalf("unexpected meta: %+v", resp.Meta)
	}
	if resp.Report.ProdLOC == 0 || len(resp.TopFiles) == 0 {
		t.Fatalf("expected non-empty scan report: %+v", resp.Report)
	}
}

func TestHandler_RepoSwitcherAndLocalhostSubdomain(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	repoA := initTestRepoAt(t, filepath.Join(home, "Orgs", "acme", "alpha"))
	repoB := initTestRepoAt(t, filepath.Join(home, "Orgs", "acme", "beta"))
	outsideDir := initTestRepo(t)

	handler, err := NewHandler(Options{Dir: repoA, Version: "0.11.0"})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}

	t.Run("assets_disable_cache", func(t *testing.T) {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, newTestRequest(http.MethodGet, "/assets/app.js"))
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-store" {
			t.Fatalf("want Cache-Control no-store, got %q", got)
		}
	})

	t.Run("allows_localhost_subdomain", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/overview", nil)
		req.Host = "ratchet.localhost"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 for ratchet.localhost, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("switches_repo_via_dir_param", func(t *testing.T) {
		rec := httptest.NewRecorder()
		target := "/api/overview?dir=" + url.QueryEscape(repoB)
		handler.ServeHTTP(rec, newTestRequest(http.MethodGet, target))
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
		}
		var resp OverviewResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if resp.Meta.Name != "beta" {
			t.Fatalf("want repo name beta, got %q", resp.Meta.Name)
		}
	})

	t.Run("browses_parent_folder", func(t *testing.T) {
		rec := httptest.NewRecorder()
		target := "/api/repos?browse=" + url.QueryEscape(filepath.Join(home, "Orgs", "acme"))
		handler.ServeHTTP(rec, newTestRequest(http.MethodGet, target))
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
		}
		var resp BrowseResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if len(resp.Entries) != 2 || !resp.Entries[0].IsGit {
			t.Fatalf("expected 2 git entries, got %+v", resp.Entries)
		}
	})

	t.Run("rejects_dir_outside_home", func(t *testing.T) {
		rec := httptest.NewRecorder()
		target := "/api/overview?dir=" + url.QueryEscape(outsideDir)
		handler.ServeHTTP(rec, newTestRequest(http.MethodGet, target))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for outside dir, got %d", rec.Code)
		}
	})

	t.Run("rejects_nonexistent_dir", func(t *testing.T) {
		rec := httptest.NewRecorder()
		target := "/api/overview?dir=" + url.QueryEscape(filepath.Join(home, "nope"))
		handler.ServeHTTP(rec, newTestRequest(http.MethodGet, target))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for missing dir, got %d", rec.Code)
		}
	})
}
