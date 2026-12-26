package analyze

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
)

type protectEntry struct {
	path string
	rel  string
	loc  int
}

type protectScope struct {
	entries []protectEntry
	loc     int
}

func collectProtectScopes(fileLOC map[string]int, rulePath string) map[string]*protectScope {
	norm := strings.TrimSuffix(strings.TrimPrefix(path.Clean(rulePath), "./"), "/")
	if norm == "" {
		return nil
	}
	isGlob := strings.ContainsAny(norm, "*?")
	if isGlob && strings.HasSuffix(norm, "/**") {
		norm = strings.TrimSuffix(norm, "/**")
		if norm == "" {
			norm = "."
		}
		isGlob = strings.ContainsAny(norm, "*?")
	}

	paths := make([]string, 0, len(fileLOC))
	for filePath := range fileLOC {
		paths = append(paths, filePath)
	}
	sort.Strings(paths)

	scopes := map[string]*protectScope{}
	for _, filePath := range paths {
		cleanFile := strings.TrimPrefix(path.Clean(filePath), "./")
		scopeKey, relPath, ok := matchProtectScope(norm, isGlob, cleanFile)
		if !ok {
			continue
		}
		if scopes[scopeKey] == nil {
			scopes[scopeKey] = &protectScope{}
		}
		loc := fileLOC[filePath]
		scopes[scopeKey].entries = append(scopes[scopeKey].entries, protectEntry{path: cleanFile, rel: relPath, loc: loc})
		scopes[scopeKey].loc += loc
	}
	return scopes
}

func matchProtectScope(rulePath string, isGlob bool, filePath string) (string, string, bool) {
	if rulePath == "." {
		return ".", filePath, true
	}
	if !isGlob {
		if filePath == rulePath {
			return filePath, path.Base(filePath), true
		}
		if strings.HasPrefix(filePath, rulePath+"/") {
			return rulePath, strings.TrimPrefix(filePath, rulePath+"/"), true
		}
		return "", "", false
	}
	if dir := path.Dir(filePath); dir != "." {
		segs := strings.Split(dir, "/")
		for i := 1; i <= len(segs); i++ {
			cand := strings.Join(segs[:i], "/")
			if config.MatchGlob(rulePath, cand) {
				return cand, strings.TrimPrefix(filePath, cand+"/"), true
			}
		}
	}
	if config.MatchGlob(rulePath, filePath) {
		return filePath, path.Base(filePath), true
	}
	return "", "", false
}

func isAllowedProtectFile(relPath string, allowFiles []string) bool {
	if len(allowFiles) == 0 {
		return true
	}
	for _, pat := range allowFiles {
		if config.MatchGlob(pat, relPath) {
			return true
		}
	}
	return false
}

func sortedScopeKeys(scopes map[string]*protectScope) []string {
	keys := make([]string, 0, len(scopes))
	for k := range scopes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func protectReasonSuffix(reason string) string {
	if strings.TrimSpace(reason) == "" {
		return ""
	}
	return " (" + reason + ")"
}

func protectScanViolations(rep model.Report, cfg config.Config) []model.Violation {
	var out []model.Violation
	add := func(rule, target, file, msg, fix string, head int) {
		if !cfg.IsWaived(rule, target) {
			out = append(out, model.Violation{Rule: rule, Target: target, File: file, Message: msg, Fix: fix, Head: head})
		}
	}
	for _, rule := range cfg.Protect {
		scopes := collectProtectScopes(rep.FileLOC, rule.Path)
		suffix := protectReasonSuffix(rule.Reason)
		for _, scopeKey := range sortedScopeKeys(scopes) {
			sc := scopes[scopeKey]
			for _, entry := range sc.entries {
				if !isAllowedProtectFile(entry.rel, rule.AllowFiles) {
					add("protect-file", entry.path, entry.path,
						fmt.Sprintf("%s is not allowed in %s%s", entry.path, scopeKey, suffix),
						fmt.Sprintf("Move %s out of %s or rename to match allow_files.", entry.path, scopeKey),
						entry.loc)
				}
			}
			if rule.MaxFiles > 0 && len(sc.entries) > rule.MaxFiles {
				add("protect-files", scopeKey, "",
					fmt.Sprintf("%s has %d prod files (max %d)%s", scopeKey, len(sc.entries), rule.MaxFiles, suffix),
					fmt.Sprintf("Consolidate or move files out of %s so it has <= %d prod files.", scopeKey, rule.MaxFiles),
					len(sc.entries))
			}
			if rule.MaxLOC > 0 && sc.loc > rule.MaxLOC {
				add("protect-loc", scopeKey, "",
					fmt.Sprintf("%s is %d LOC (max %d)%s", scopeKey, sc.loc, rule.MaxLOC, suffix),
					fmt.Sprintf("Move logic out of %s so it stays <= %d LOC.", scopeKey, rule.MaxLOC),
					sc.loc)
			}
		}
	}
	return out
}

func protectDiffViolations(base, head model.Report, cfg config.Config) []model.Violation {
	var out []model.Violation
	add := func(rule, target, file, msg, fix string, bVal, hVal int) {
		if !cfg.IsWaived(rule, target) {
			out = append(out, model.Violation{Rule: rule, Target: target, File: file, Message: msg, Fix: fix, Base: bVal, Head: hVal})
		}
	}
	for _, rule := range cfg.Protect {
		baseScopes := collectProtectScopes(base.FileLOC, rule.Path)
		headScopes := collectProtectScopes(head.FileLOC, rule.Path)
		suffix := protectReasonSuffix(rule.Reason)
		for _, scopeKey := range sortedScopeKeys(headScopes) {
			hs, bs := headScopes[scopeKey], baseScopes[scopeKey]
			baseCount, baseLOC := 0, 0
			baseEntryLOC := map[string]int{}
			if bs != nil {
				baseCount, baseLOC = len(bs.entries), bs.loc
				for _, be := range bs.entries {
					baseEntryLOC[be.rel] = be.loc
				}
			}
			for _, entry := range hs.entries {
				if isAllowedProtectFile(entry.rel, rule.AllowFiles) {
					continue
				}
				bLOC, existed := baseEntryLOC[entry.rel]
				if !existed {
					add("protect-file", entry.path, entry.path,
						fmt.Sprintf("new disallowed file %s in %s%s", entry.path, scopeKey, suffix),
						fmt.Sprintf("Move %s out of %s or remove it.", entry.path, scopeKey),
						0, entry.loc)
				} else if entry.loc > bLOC {
					add("protect-file", entry.path, entry.path,
						fmt.Sprintf("disallowed file %s grew %d -> %d LOC (+%d) in %s%s", entry.path, bLOC, entry.loc, entry.loc-bLOC, scopeKey, suffix),
						fmt.Sprintf("Do not grow disallowed file %s in %s; move new logic out.", entry.path, scopeKey),
						bLOC, entry.loc)
				}
			}
			if rule.MaxFiles > 0 && len(hs.entries) > rule.MaxFiles && len(hs.entries) > baseCount {
				add("protect-files", scopeKey, "",
					fmt.Sprintf("%s grew %d -> %d prod files (max %d)%s", scopeKey, baseCount, len(hs.entries), rule.MaxFiles, suffix),
					fmt.Sprintf("Do not add files to %s (max %d prod files).", scopeKey, rule.MaxFiles),
					baseCount, len(hs.entries))
			}
			if rule.MaxLOC > 0 && hs.loc > rule.MaxLOC && hs.loc > baseLOC {
				add("protect-loc", scopeKey, "",
					fmt.Sprintf("%s grew %d -> %d LOC (+%d, max %d)%s", scopeKey, baseLOC, hs.loc, hs.loc-baseLOC, rule.MaxLOC, suffix),
					fmt.Sprintf("Move new logic out of %s so it does not exceed %d LOC.", scopeKey, rule.MaxLOC),
					baseLOC, hs.loc)
			}
		}
	}
	return out
}
