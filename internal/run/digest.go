package run

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
)

const (
	DigestStartMarker = "<!-- ratchet:contract:start -->"
	DigestEndMarker   = "<!-- ratchet:contract:end -->"
)

type DigestOpts struct {
	Dir       string
	Config    string
	WritePath string
	CheckPath string
}

var qualityRuleNames = []string{
	"forbidden-suffix",
	"test-name",
	"telescoping-wrapper",
	"file-hygiene",
	"code-golf",
	"func-complexity",
	"func-params",
	"func-tail",
	"ast-clone",
	"near-duplicate",
	"pkg-hub",
	"pkg-island",
	"file-import-weight",
	"churn-hotspot",
	"temp-spike",
	"temporal-coupling",
	"ref-drop",
	"ref-explosion",
}

func RenderContractDigest(cfg config.Config) string {
	var b strings.Builder
	b.WriteString(DigestStartMarker + "\n")
	b.WriteString("## Ratchet contract\n\n")
	fmt.Fprintf(&b, "- Caps: cmd_loc=%d, file_loc=%d, god_methods=%d, god_files=%d, test_only_loc=%d, parallel_loc=%d\n",
		cfg.Caps.CmdLOC, cfg.Caps.FileLOC, cfg.Caps.GodMethods, cfg.Caps.GodFiles, cfg.Caps.TestOnlyLOC, cfg.Caps.ParallelLOC)

	if strings.TrimSpace(cfg.Window.Since) != "" {
		fmt.Fprintf(&b, "- Window: since=%s, max_added=%d, min_del_pct=%d, file_growth=%d, cmd_growth=%d, freeze_growth=%d\n",
			cfg.Window.Since, cfg.Window.MaxAdded, cfg.Window.MinDelPct, cfg.Window.FileGrowth, cfg.Window.CmdGrowth, cfg.Window.FreezeGrowth)
	} else {
		fmt.Fprintf(&b, "- Window: commits=%d, max_added=%d, min_del_pct=%d, file_growth=%d, cmd_growth=%d, freeze_growth=%d\n",
			cfg.Window.Commits, cfg.Window.MaxAdded, cfg.Window.MinDelPct, cfg.Window.FileGrowth, cfg.Window.CmdGrowth, cfg.Window.FreezeGrowth)
	}

	writeDigestProtect(&b, cfg.Protect)
	writeDigestFreeze(&b, cfg.Freeze)
	writeDigestAppendOnly(&b, cfg.AppendOnly)
	writeDigestForbidImports(&b, cfg.ForbidImports)
	writeDigestSyncGroups(&b, cfg.MustBeInSync)
	writeDigestChangedWith(&b, cfg.ChangedWith)

	var blocking []string
	for _, rule := range qualityRuleNames {
		if cfg.Quality.RuleMode(rule) == model.SeverityError {
			blocking = append(blocking, rule)
		}
	}
	if len(blocking) > 0 {
		fmt.Fprintf(&b, "- Blocking quality rules: %s\n", strings.Join(blocking, ", "))
	}
	b.WriteString(DigestEndMarker)
	return b.String()
}

func writeDigestProtect(b *strings.Builder, rules []config.ProtectRule) {
	if len(rules) == 0 {
		return
	}
	items := make([]string, 0, len(rules))
	for _, rule := range rules {
		var limits []string
		if len(rule.AllowFiles) > 0 {
			limits = append(limits, "allow="+strings.Join(rule.AllowFiles, "|"))
		}
		if rule.MaxFiles > 0 {
			limits = append(limits, fmt.Sprintf("max_files=%d", rule.MaxFiles))
		}
		if rule.MaxLOC > 0 {
			limits = append(limits, fmt.Sprintf("max_loc=%d", rule.MaxLOC))
		}
		items = append(items, fmt.Sprintf("%s (%s)", rule.Path, strings.Join(limits, ", ")))
	}
	fmt.Fprintf(b, "- Protect: %s\n", strings.Join(items, "; "))
}

func writeDigestFreeze(b *strings.Builder, rules []config.FreezeRule) {
	if len(rules) == 0 {
		return
	}
	paths := make([]string, 0, len(rules))
	for _, rule := range rules {
		paths = append(paths, rule.Path)
	}
	fmt.Fprintf(b, "- Freeze: %s\n", strings.Join(paths, ", "))
}

func writeDigestAppendOnly(b *strings.Builder, rules []config.AppendOnlyRule) {
	var items []string
	for _, rule := range rules {
		if rule.Mode == "off" {
			continue
		}
		mode := rule.Mode
		if mode == "" {
			mode = model.SeverityError
		}
		items = append(items, fmt.Sprintf("%s (%s)", rule.Path, mode))
	}
	if len(items) > 0 {
		fmt.Fprintf(b, "- Append-only: %s\n", strings.Join(items, ", "))
	}
}

func writeDigestForbidImports(b *strings.Builder, rules []config.ImportRule) {
	if len(rules) == 0 {
		return
	}
	items := make([]string, 0, len(rules))
	for _, rule := range rules {
		items = append(items, rule.From+" -> "+rule.To)
	}
	fmt.Fprintf(b, "- Forbid imports: %s\n", strings.Join(items, "; "))
}

func writeDigestSyncGroups(b *strings.Builder, rules []config.SyncGroupRule) {
	var items []string
	for _, rule := range rules {
		if rule.Mode == "off" {
			continue
		}
		mode := rule.Mode
		if mode == "" {
			mode = model.SeverityWarn
		}
		items = append(items, fmt.Sprintf("[%s] (%s)", strings.Join(rule.Paths, ", "), mode))
	}
	if len(items) > 0 {
		fmt.Fprintf(b, "- Must be in sync: %s\n", strings.Join(items, "; "))
	}
}

func writeDigestChangedWith(b *strings.Builder, rules []config.ChangedWithRule) {
	var items []string
	for _, rule := range rules {
		if rule.Mode == "off" {
			continue
		}
		mode := rule.Mode
		if mode == "" {
			mode = model.SeverityWarn
		}
		items = append(items, fmt.Sprintf("%s -> %s (%s)", rule.When, rule.Expect, mode))
	}
	if len(items) > 0 {
		fmt.Fprintf(b, "- Changed with: %s\n", strings.Join(items, "; "))
	}
}

func extractDigestBlock(content string) (startIdx, endIdx int, foundStart, foundEnd bool) {
	startIdx = strings.Index(content, DigestStartMarker)
	if startIdx < 0 {
		return -1, -1, false, false
	}
	relEnd := strings.Index(content[startIdx:], DigestEndMarker)
	if relEnd < 0 {
		return startIdx, -1, true, false
	}
	return startIdx, startIdx + relEnd + len(DigestEndMarker), true, true
}

func CheckDigestBytes(data []byte, cfg config.Config, filePath string) *model.Violation {
	content := string(data)
	startIdx, endIdx, foundStart, foundEnd := extractDigestBlock(content)
	if !foundStart {
		return nil
	}
	expected := RenderContractDigest(cfg)
	if foundEnd && content[startIdx:endIdx] == expected {
		return nil
	}
	return &model.Violation{
		Rule:     "contract-digest",
		Severity: model.SeverityWarn,
		Target:   filePath,
		File:     filePath,
		Message:  fmt.Sprintf("%s contract digest is out of date with ratchet.yaml", filePath),
		Fix:      fmt.Sprintf("Run `ratchet digest --write %s` to refresh the contract block.", filePath),
	}
}

func Digest(out io.Writer, opts DigestOpts) (int, error) {
	if opts.WritePath != "" && opts.CheckPath != "" {
		return 2, fmt.Errorf("digest: --write and --check cannot both be set")
	}
	cfg, err := config.Load(opts.Dir, opts.Config)
	if err != nil {
		return 2, err
	}
	block := RenderContractDigest(cfg)
	if opts.CheckPath != "" {
		return checkDigestFile(out, opts.CheckPath, block)
	}
	if opts.WritePath != "" {
		return writeDigestFile(out, opts.WritePath, block)
	}
	fmt.Fprintln(out, block)
	return 0, nil
}

func checkDigestFile(out io.Writer, filePath, expected string) (int, error) {
	data, err := os.ReadFile(filePath)
	if errors.Is(err, os.ErrNotExist) {
		fmt.Fprintf(out, "STALE: %s does not exist\n", filePath)
		return 1, nil
	}
	if err != nil {
		return 2, err
	}
	content := string(data)
	startIdx, endIdx, foundStart, foundEnd := extractDigestBlock(content)
	if !foundStart || !foundEnd {
		fmt.Fprintf(out, "STALE: %s is missing ratchet contract markers\n", filePath)
		return 1, nil
	}
	if content[startIdx:endIdx] != expected {
		fmt.Fprintf(out, "STALE: %s contract digest differs from config\n", filePath)
		return 1, nil
	}
	fmt.Fprintf(out, "OK: %s contract digest is up to date\n", filePath)
	return 0, nil
}

func writeDigestFile(out io.Writer, filePath, block string) (int, error) {
	data, err := os.ReadFile(filePath)
	if errors.Is(err, os.ErrNotExist) {
		if err := os.WriteFile(filePath, []byte(block+"\n"), 0o644); err != nil {
			return 2, err
		}
		fmt.Fprintf(out, "WROTE: %s\n", filePath)
		return 0, nil
	}
	if err != nil {
		return 2, err
	}
	content := string(data)
	startIdx, endIdx, foundStart, foundEnd := extractDigestBlock(content)
	if foundStart && !foundEnd {
		return 2, fmt.Errorf("digest: %s contains start marker without matching end marker", filePath)
	}
	var updated string
	if foundStart {
		updated = content[:startIdx] + block + content[endIdx:]
	} else {
		sep := "\n\n"
		if strings.HasSuffix(content, "\n\n") || content == "" {
			sep = ""
		} else if strings.HasSuffix(content, "\n") {
			sep = "\n"
		}
		updated = content + sep + block + "\n"
	}
	if err := os.WriteFile(filePath, []byte(updated), 0o644); err != nil {
		return 2, err
	}
	fmt.Fprintf(out, "UPDATED: %s\n", filePath)
	return 0, nil
}
