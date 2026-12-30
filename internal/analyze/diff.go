package analyze

import (
	"fmt"
	"sort"

	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
)

func ScanViolations(rep model.Report, cfg config.Config) []model.Violation {
	var out []model.Violation
	add := func(rule, target, file, msg, fix string, head int) {
		if cfg.IsWaived(rule, target) {
			return
		}
		out = append(out, model.Violation{Rule: rule, Target: target, File: file, Message: msg, Fix: fix, Head: head})
	}

	if rep.FileCount == 0 {
		out = append(out, model.Violation{
			Rule:    "zero-targets",
			Target:  ".",
			Message: "zero source files scanned (check path or exclude globs)",
			Fix:     "Verify target directory and exclude globs in ratchet.yaml.",
		})
		return out
	}

	bins := rep.OverCapCmdBins(cfg.Caps.CmdLOC)
	sort.Strings(bins)
	for _, bin := range bins {
		loc := rep.CmdBins[bin]
		add("cmd-loc", bin, "",
			fmt.Sprintf("%s is %d LOC (cap %d)", bin, loc, cfg.Caps.CmdLOC),
			fmt.Sprintf("Move business logic out of %s into internal/ packages so %s stays thin wiring (<= %d LOC).", bin, bin, cfg.Caps.CmdLOC),
			loc)
	}
	for _, bf := range rep.BigFiles {
		capLOC := cfg.Caps.FileLOCFor(bf.Path)
		add("file-loc", bf.Path, bf.Path,
			fmt.Sprintf("%s is %d LOC (cap %d)", bf.Path, bf.LOC, capLOC),
			fmt.Sprintf("Split %s along responsibility seams into cohesive files <= %d LOC.", bf.Path, capLOC),
			bf.LOC)
	}
	for _, g := range rep.GodTypes {
		add("god-type", g.Key, g.File,
			fmt.Sprintf("%s has %d methods across %d file(s) (%d LOC)", g.Key, g.Methods, g.Files, g.LOC),
			fmt.Sprintf("Decompose %s into smaller single-responsibility types.", g.Name),
			g.Methods)
	}
	for _, t := range rep.TestOnlyTypes {
		add("test-only-prod", t.Key, t.File,
			fmt.Sprintf("%s has 0 prod refs, %d test refs (%d LOC)", t.Key, t.TestRefs, t.LOC),
			fmt.Sprintf("Delete %s or move it into test-only files; it has zero production callers.", t.Name),
			t.LOC)
	}
	for _, p := range rep.Parallels {
		add("parallel-impl", p.Key, "",
			fmt.Sprintf("%s: %s (%d LOC) <-> %s (%d LOC) share %d methods", p.Dir, p.A, p.ALOC, p.B, p.BLOC, p.Shared),
			fmt.Sprintf("Collapse %s and %s in %s into one implementation or delete the legacy/fake copy.", p.A, p.B, p.Dir),
			p.Shared)
	}
	for _, u := range rep.UnwiredPkgs {
		add("unwired-pkg", u, "",
			fmt.Sprintf("%s is unreachable from any main package", u),
			fmt.Sprintf("Wire %s into a main binary or delete the dead package.", u),
			1)
	}
	for _, fi := range rep.ForbiddenImports {
		msg := fmt.Sprintf("%s imports %s (forbid %s)", fi.From, fi.Import, fi.Rule)
		if fi.Reason != "" {
			msg += ": " + fi.Reason
		}
		add("forbid-import", fi.Key, fi.From, msg,
			fmt.Sprintf("Remove import of %s from %s and depend on the allowed public boundary instead.", fi.Import, fi.From),
			1)
	}
	out = append(out, protectScanViolations(rep, cfg)...)
	out = append(out, qualityScanViolations(rep, cfg)...)
	out = append(out, couplingScanViolations(rep, cfg)...)
	return out
}

func Diff(base, head model.Report, cfg config.Config) []model.Violation {
	var out []model.Violation
	add := func(rule, target, file, msg, fix string, bVal, hVal int) {
		if cfg.IsWaived(rule, target) {
			return
		}
		out = append(out, model.Violation{Rule: rule, Target: target, File: file, Message: msg, Fix: fix, Base: bVal, Head: hVal})
	}

	if head.FileCount == 0 {
		out = append(out, model.Violation{
			Rule:    "zero-targets",
			Target:  ".",
			Message: "zero source files scanned in head",
			Fix:     "Verify target directory and exclude globs in ratchet.yaml.",
		})
		return out
	}

	var headBins []string
	for bin := range head.CmdBins {
		headBins = append(headBins, bin)
	}
	sort.Strings(headBins)
	for _, bin := range headBins {
		hLOC := head.CmdBins[bin]
		bLOC := base.CmdBins[bin]
		if hLOC > cfg.Caps.CmdLOC && (bLOC == 0 || hLOC-bLOC > cfg.Slack.CmdLOC) {
			add("cmd-loc", bin, "",
				fmt.Sprintf("%s grew %d -> %d LOC (+%d, cap %d)", bin, bLOC, hLOC, hLOC-bLOC, cfg.Caps.CmdLOC),
				fmt.Sprintf("Move new logic from %s into internal/ so %s stays <= %d LOC.", bin, bin, max(bLOC, cfg.Caps.CmdLOC)),
				bLOC, hLOC)
		}
	}

	for _, bf := range head.BigFiles {
		capLOC := cfg.Caps.FileLOCFor(bf.Path)
		if capLOC <= 0 {
			continue
		}
		bLOC := base.FileLOC[bf.Path]
		if bLOC == 0 || bf.LOC-bLOC > cfg.Slack.FileLOC {
			add("file-loc", bf.Path, bf.Path,
				fmt.Sprintf("%s grew %d -> %d LOC (+%d, cap %d)", bf.Path, bLOC, bf.LOC, bf.LOC-bLOC, capLOC),
				fmt.Sprintf("Split new logic out of %s into its own file (or delete >=%d lines) so it does not grow.", bf.Path, bf.LOC-max(bLOC, capLOC)),
				bLOC, bf.LOC)
		}
	}

	for _, fr := range cfg.Freeze {
		bLOC := base.PrefixLOC(fr.Path)
		hLOC := head.PrefixLOC(fr.Path)
		if hLOC-bLOC > cfg.Slack.FreezeLOC {
			msg := fmt.Sprintf("frozen %s grew %d -> %d LOC (+%d)", fr.Path, bLOC, hLOC, hLOC-bLOC)
			fix := fmt.Sprintf("Path %s is frozen: move new work to the replacement path or delete >=%d lines here.", fr.Path, hLOC-bLOC)
			if fr.Reason != "" {
				msg += " (" + fr.Reason + ")"
				fix = fmt.Sprintf("Path %s is frozen (%s): move new work there or delete >=%d lines here.", fr.Path, fr.Reason, hLOC-bLOC)
			}
			add("freeze", fr.Path, "", msg, fix, bLOC, hLOC)
		}
	}

	baseGod := map[string]model.TypeSummary{}
	for _, g := range base.GodTypes {
		baseGod[g.Key] = g
	}
	for _, g := range head.GodTypes {
		bg, existed := baseGod[g.Key]
		if !existed {
			add("god-type", g.Key, g.File,
				fmt.Sprintf("new god type %s (%d methods, %d files, %d LOC)", g.Key, g.Methods, g.Files, g.LOC),
				fmt.Sprintf("Split %s into smaller focused types before merging.", g.Name),
				0, g.Methods)
		} else if g.Methods-bg.Methods > cfg.Slack.GodMethods {
			add("god-type", g.Key, g.File,
				fmt.Sprintf("god type %s grew %d -> %d methods (+%d)", g.Key, bg.Methods, g.Methods, g.Methods-bg.Methods),
				fmt.Sprintf("Do not add methods to %s; extract a new focused type/package for the new behavior.", g.Name),
				bg.Methods, g.Methods)
		}
	}

	baseTO := map[string]model.TypeSummary{}
	for _, t := range base.TestOnlyTypes {
		baseTO[t.Key] = t
	}
	for _, t := range head.TestOnlyTypes {
		bt, existed := baseTO[t.Key]
		if !existed {
			add("test-only-prod", t.Key, t.File,
				fmt.Sprintf("new test-only prod type %s (%d LOC, %d test refs)", t.Key, t.LOC, t.TestRefs),
				fmt.Sprintf("Move %s into test files or wire it into production; do not ship test-only fakes in prod files.", t.Name),
				0, t.LOC)
		} else if t.LOC > bt.LOC {
			add("test-only-prod", t.Key, t.File,
				fmt.Sprintf("test-only prod type %s grew %d -> %d LOC (+%d)", t.Key, bt.LOC, t.LOC, t.LOC-bt.LOC),
				fmt.Sprintf("Do not expand test-only type %s; migrate tests to the real implementation or delete it.", t.Name),
				bt.LOC, t.LOC)
		}
	}

	basePar := map[string]model.ParallelPair{}
	for _, p := range base.Parallels {
		basePar[p.Key] = p
	}
	for _, p := range head.Parallels {
		bp, existed := basePar[p.Key]
		if !existed {
			add("parallel-impl", p.Key, "",
				fmt.Sprintf("new parallel impl %s: %s <-> %s (%d shared methods)", p.Dir, p.A, p.B, p.Shared),
				fmt.Sprintf("Do not introduce parallel implementation %s beside %s; replace or reuse one implementation.", p.A, p.B),
				0, p.Shared)
		} else if p.Shared > bp.Shared {
			add("parallel-impl", p.Key, "",
				fmt.Sprintf("parallel impl %s grew %d -> %d shared methods (+%d)", p.Key, bp.Shared, p.Shared, p.Shared-bp.Shared),
				fmt.Sprintf("Do not duplicate new methods across %s and %s; delete the legacy/fake implementation.", p.A, p.B),
				bp.Shared, p.Shared)
		}
	}

	baseUnwired := map[string]bool{}
	for _, u := range base.UnwiredPkgs {
		baseUnwired[u] = true
	}
	for _, u := range head.UnwiredPkgs {
		if !baseUnwired[u] {
			add("unwired-pkg", u, "",
				fmt.Sprintf("new unwired internal package %s", u),
				fmt.Sprintf("Wire %s into a main entrypoint in this PR or remove the unused package.", u),
				0, 1)
		}
	}

	baseForbid := map[string]bool{}
	for _, fi := range base.ForbiddenImports {
		baseForbid[fi.Key] = true
	}
	for _, fi := range head.ForbiddenImports {
		if !baseForbid[fi.Key] {
			msg := fmt.Sprintf("new forbidden import %s -> %s (%s)", fi.From, fi.Import, fi.Rule)
			if fi.Reason != "" {
				msg += ": " + fi.Reason
			}
			add("forbid-import", fi.Key, fi.From, msg,
				fmt.Sprintf("Remove forbidden import %s from %s and use the allowed boundary instead.", fi.Import, fi.From),
				0, 1)
		}
	}

	out = append(out, protectDiffViolations(base, head, cfg)...)
	out = append(out, reblameASTClones(qualityDiffViolations(base, head, cfg), base, head, cfg)...)
	out = append(out, couplingDiffViolations(base, head, cfg)...)
	out = append(out, refDeltaDiffViolations(base, head, cfg)...)
	return out
}
