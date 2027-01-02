package ui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/veleno-dev/ratchet/internal/model"
	"github.com/veleno-dev/ratchet/internal/render"
	"github.com/veleno-dev/ratchet/internal/run"
)

func (s *server) handleIndex(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if _, err := w.Write(s.indexHTML); err != nil {
		fmt.Fprintln(os.Stderr, "ratchet ui write html:", err)
	}
}

func (s *server) targetDir(r *http.Request) (string, string, error) {
	return resolveRequestDir(s.opts.Dir, s.opts.ConfigPath, r.URL.Query().Get("dir"))
}

func (s *server) handleRepos(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Has("browse") {
		resp, err := browseDirectory(s.opts.Dir, r.URL.Query().Get("browse"))
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err)
			return
		}
		writeJSON(w, http.StatusOK, resp)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Repos []RepoItem `json:"repos"`
	}{
		Repos: discoverLocalRepos(s.opts.Dir),
	})
}

func (s *server) handleOverview(w http.ResponseWriter, r *http.Request) {
	dir, cfgPath, err := s.targetDir(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	ref, err := validateGitRef(r.URL.Query().Get("ref"))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	resp, err := buildOverview(dir, cfgPath, ref, s.opts.Version)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *server) handleDiff(w http.ResponseWriter, r *http.Request) {
	dir, cfgPath, err := s.targetDir(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	baseRef, err := validateGitRef(r.URL.Query().Get("base"))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	headRef, err := validateGitRef(r.URL.Query().Get("head"))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	if baseRef == "" {
		meta := detectRepoMeta(dir, cfgPath, s.opts.Version)
		baseRef = meta.DefaultBase
	}
	result, err := run.EvalDiff(run.DiffOpts{
		Dir:    dir,
		Base:   baseRef,
		Head:   headRef,
		Config: cfgPath,
	})
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		BaseRef    string            `json:"base_ref"`
		HeadRef    string            `json:"head_ref"`
		Pass       bool              `json:"pass"`
		Errors     int               `json:"errors"`
		BaseReport model.Report      `json:"base_report"`
		HeadReport model.Report      `json:"head_report"`
		Violations []model.Violation `json:"violations"`
	}{
		BaseRef:    result.BaseRef,
		HeadRef:    result.HeadRef,
		Pass:       len(result.Violations) == 0,
		Errors:     len(result.Violations),
		BaseReport: result.BaseReport,
		HeadReport: result.HeadReport,
		Violations: result.Violations,
	})
}

func (s *server) handleWindow(w http.ResponseWriter, r *http.Request) {
	dir, cfgPath, err := s.targetDir(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	commits := parseIntQuery(r, "commits", 0)
	since := strings.TrimSpace(r.URL.Query().Get("since"))
	ref, err := validateGitRef(r.URL.Query().Get("ref"))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	if ref == "" {
		ref = "HEAD"
	}
	wrep, ok, err := run.EvalWindow(run.WindowOpts{
		Dir:     dir,
		Ref:     ref,
		Commits: commits,
		Since:   since,
		Config:  cfgPath,
	})
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		HasHistory bool `json:"has_history"`
		Pass       bool `json:"pass"`
		Errors     int  `json:"errors"`
		Report     any  `json:"report"`
	}{
		HasHistory: ok,
		Pass:       len(wrep.Violations) == 0,
		Errors:     len(wrep.Violations),
		Report:     wrep,
	})
}

func (s *server) handleWaterfall(w http.ResponseWriter, r *http.Request) {
	dir, cfgPath, err := s.targetDir(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	step := parseIntQuery(r, "step", 0)
	limit := parseIntQuery(r, "limit", 100)
	channels := strings.TrimSpace(r.URL.Query().Get("channels"))
	if step == 0 {
		step = autoReplayStep(dir, limit)
	}
	res, err := run.EvalReplay(run.ReplayOpts{
		Dir:      dir,
		Ref:      "HEAD",
		Step:     step,
		Limit:    limit,
		Channels: channels,
		Config:   cfgPath,
	})
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, render.BuildWaterfallData(res))
}

func autoReplayStep(dir string, limit int) int {
	out, err := gitOutput(dir, "rev-list", "--first-parent", "--count", "HEAD")
	if err != nil {
		return 1
	}
	total, err := strconv.Atoi(out)
	if err != nil || total <= 25 {
		return 1
	}
	span := total
	if limit > 0 && limit < span {
		span = limit
	}
	return max(1, span/25)
}

func (s *server) handleRules(w http.ResponseWriter, r *http.Request) {
	dir, cfgPath, err := s.targetDir(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	resp, err := buildRulesResponse(dir, cfgPath, s.opts.Version)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *server) handleFile(w http.ResponseWriter, r *http.Request) {
	dir, _, err := s.targetDir(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	relPath := r.URL.Query().Get("path")
	line := parseIntQuery(r, "line", 0)
	snippet, err := readFileSnippet(dir, relPath, line, 18)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, snippet)
}

func parseIntQuery(r *http.Request, key string, fallback int) int {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return fallback
	}
	val, err := strconv.Atoi(raw)
	if err != nil || val < 0 {
		return fallback
	}
	return val
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	if err := enc.Encode(payload); err != nil {
		fmt.Fprintln(os.Stderr, "ratchet ui write json:", err)
	}
}

func writeJSONError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
