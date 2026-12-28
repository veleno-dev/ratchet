package analyze

import (
	"bytes"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
)

type AppendFilePair struct {
	Base          []byte
	Head          []byte
	ExistedInBase bool
	ExistsInHead  bool
}

type ContractDiffInput struct {
	ChangedFiles []string
	AppendFiles  map[string]AppendFilePair
}

type BlessContext struct {
	HeadSHA      string
	ParentSHA    string
	TrailerBless []config.BlessOverride
}

func cleanContractPath(raw string) string {
	cleaned := strings.TrimPrefix(path.Clean(strings.TrimSpace(raw)), "./")
	return strings.TrimSuffix(cleaned, "/")
}

// MatchContractPath matches via MatchGlob, or by exact/directory-prefix when pattern has no wildcard.
func MatchContractPath(pattern, filePath string) bool {
	if config.MatchGlob(pattern, filePath) {
		return true
	}
	normPattern := cleanContractPath(pattern)
	if normPattern == "" || normPattern == "." || strings.ContainsAny(normPattern, "*?") {
		return false
	}
	normFile := cleanContractPath(filePath)
	return normFile == normPattern || strings.HasPrefix(normFile, normPattern+"/")
}

func firstMatchingFile(changed []string, pattern string) string {
	for _, filePath := range changed {
		if MatchContractPath(pattern, filePath) {
			return filePath
		}
	}
	return ""
}

func contractSeverity(mode, defaultMode string) string {
	if mode == "" {
		return defaultMode
	}
	return mode
}

func withReason(msg, reason string) string {
	if strings.TrimSpace(reason) == "" {
		return msg
	}
	return msg + ": " + reason
}

func firstDiffLine(base, head []byte) int {
	limit := min(len(base), len(head))
	line := 1
	for i := 0; i < limit; i++ {
		if base[i] != head[i] {
			return line
		}
		if base[i] == '\n' {
			line++
		}
	}
	return line
}

func EvaluateContracts(in ContractDiffInput, cfg config.Config) []model.Violation {
	var viols []model.Violation
	viols = append(viols, evalMustBeInSync(in.ChangedFiles, cfg)...)
	viols = append(viols, evalChangedWith(in.ChangedFiles, cfg)...)
	viols = append(viols, evalAppendOnly(in, cfg)...)
	return viols
}

func checkSyncGroup(changed []string, rule config.SyncGroupRule, cfg config.Config) (model.Violation, bool) {
	if rule.Mode == "off" || len(rule.Paths) < 2 {
		return model.Violation{}, false
	}
	var matched, missing []string
	firstFile := ""
	for _, pattern := range rule.Paths {
		hit := firstMatchingFile(changed, pattern)
		if hit == "" {
			missing = append(missing, pattern)
			continue
		}
		matched = append(matched, pattern)
		if firstFile == "" {
			firstFile = hit
		}
	}
	if len(matched) == 0 || len(missing) == 0 {
		return model.Violation{}, false
	}
	target := strings.Join(rule.Paths, ", ")
	if cfg.IsWaived("must-be-in-sync", target) {
		return model.Violation{}, false
	}
	msg := fmt.Sprintf("changed %s without updating %s", strings.Join(matched, ", "), strings.Join(missing, ", "))
	return model.Violation{
		Rule:     "must-be-in-sync",
		Severity: contractSeverity(rule.Mode, model.SeverityWarn),
		Target:   target,
		File:     firstFile,
		Message:  withReason(msg, rule.Reason),
		Fix:      fmt.Sprintf("Update %s in the same change or bless this commit if intentional.", strings.Join(missing, ", ")),
	}, true
}

func evalMustBeInSync(changed []string, cfg config.Config) []model.Violation {
	var viols []model.Violation
	for _, rule := range cfg.MustBeInSync {
		if viol, ok := checkSyncGroup(changed, rule, cfg); ok {
			viols = append(viols, viol)
		}
	}
	return viols
}

func evalChangedWith(changed []string, cfg config.Config) []model.Violation {
	var viols []model.Violation
	for _, rule := range cfg.ChangedWith {
		if rule.Mode == "off" {
			continue
		}
		whenFile := firstMatchingFile(changed, rule.When)
		if whenFile == "" {
			continue
		}
		if firstMatchingFile(changed, rule.Expect) != "" {
			continue
		}
		target := rule.When + " -> " + rule.Expect
		if cfg.IsWaived("changed-with", target) {
			continue
		}
		msg := fmt.Sprintf("changed %s without updating %s", rule.When, rule.Expect)
		viols = append(viols, model.Violation{
			Rule:     "changed-with",
			Severity: contractSeverity(rule.Mode, model.SeverityWarn),
			Target:   target,
			File:     whenFile,
			Message:  withReason(msg, rule.Reason),
			Fix:      fmt.Sprintf("Update %s alongside %s or bless this commit if intentional.", rule.Expect, rule.When),
		})
	}
	return viols
}

func checkAppendOnlyFile(filePath string, pair AppendFilePair, rule config.AppendOnlyRule) (model.Violation, bool) {
	if !pair.ExistedInBase {
		return model.Violation{}, false
	}
	severity := contractSeverity(rule.Mode, model.SeverityError)
	if !pair.ExistsInHead {
		msg := fmt.Sprintf("append-only file %s was deleted", filePath)
		return model.Violation{
			Rule:     "append-only",
			Severity: severity,
			Target:   filePath,
			File:     filePath,
			Message:  withReason(msg, rule.Reason),
			Fix:      fmt.Sprintf("Restore %s; append-only files must not be deleted.", filePath),
		}, true
	}
	if bytes.HasPrefix(pair.Head, pair.Base) {
		return model.Violation{}, false
	}
	line := firstDiffLine(pair.Base, pair.Head)
	msg := fmt.Sprintf("append-only file %s modified existing content at line %d", filePath, line)
	return model.Violation{
		Rule:     "append-only",
		Severity: severity,
		Target:   filePath,
		File:     filePath,
		Line:     line,
		Message:  withReason(msg, rule.Reason),
		Fix:      fmt.Sprintf("Keep existing bytes of %s unchanged and only append new content.", filePath),
	}, true
}

func evalAppendOnly(in ContractDiffInput, cfg config.Config) []model.Violation {
	var viols []model.Violation
	changed := append([]string(nil), in.ChangedFiles...)
	sort.Strings(changed)
	for _, rule := range cfg.AppendOnly {
		if rule.Mode == "off" {
			continue
		}
		for _, filePath := range changed {
			if !MatchContractPath(rule.Path, filePath) || cfg.IsWaived("append-only", filePath) {
				continue
			}
			pair, ok := in.AppendFiles[filePath]
			if !ok {
				continue
			}
			if viol, failed := checkAppendOnlyFile(filePath, pair, rule); failed {
				viols = append(viols, viol)
			}
		}
	}
	return viols
}

func commitMatches(prefix, fullSHA string) bool {
	p := strings.ToLower(strings.TrimSpace(prefix))
	sha := strings.ToLower(strings.TrimSpace(fullSHA))
	return p != "" && sha != "" && strings.HasPrefix(sha, p)
}

func shortCommit(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

func blessMatchesViolation(bless config.BlessOverride, viol model.Violation) bool {
	return bless.Rule == viol.Rule && (bless.Target == viol.Target || config.MatchGlob(bless.Target, viol.Target))
}

func isBlessed(viol model.Violation, active []config.BlessOverride) bool {
	for _, bless := range active {
		if blessMatchesViolation(bless, viol) {
			return true
		}
	}
	return false
}

func ApplyBless(viols []model.Violation, cfg config.Config, ctx BlessContext) []model.Violation {
	var active []config.BlessOverride
	var stale []model.Violation
	for _, bless := range cfg.Bless {
		if commitMatches(bless.Commit, ctx.HeadSHA) || commitMatches(bless.Commit, ctx.ParentSHA) {
			active = append(active, bless)
			continue
		}
		if ctx.HeadSHA != "" {
			target := bless.Rule + ":" + bless.Target
			if cfg.IsWaived("stale-bless", target) {
				continue
			}
			msg := fmt.Sprintf("bless entry for %s (%s) commit %s does not match head %s",
				bless.Rule, bless.Target, shortCommit(bless.Commit), shortCommit(ctx.HeadSHA))
			if ctx.ParentSHA != "" {
				msg += " or parent " + shortCommit(ctx.ParentSHA)
			}
			stale = append(stale, model.Violation{
				Rule:     "stale-bless",
				Severity: model.SeverityWarn,
				Target:   target,
				Message:  msg,
				Fix:      "Remove or update the stale bless entry in ratchet.yaml.",
			})
		}
	}
	active = append(active, ctx.TrailerBless...)

	out := make([]model.Violation, 0, len(viols)+len(stale))
	for _, viol := range viols {
		if !isBlessed(viol, active) {
			out = append(out, viol)
		}
	}
	return append(out, stale...)
}
