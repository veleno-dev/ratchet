package analyze_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/veleno-dev/ratchet/internal/analyze"
	"github.com/veleno-dev/ratchet/internal/config"
	"github.com/veleno-dev/ratchet/internal/model"
)

func genGoMethods(pkg, typ string, count int, bodyLines int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "package %s\n\ntype %s struct{}\n", pkg, typ)
	for i := 0; i < count; i++ {
		fmt.Fprintf(&b, "func (t *%s) M%d() {\n", typ, i)
		for l := 0; l < bodyLines; l++ {
			b.WriteString("\t_ = 1\n")
		}
		b.WriteString("}\n")
	}
	return b.String()
}

func genPyClass(name string, methods int, bodyLines int, refOther string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "class %s:\n", name)
	b.WriteString("    def __init__(self):\n        \"\"\"class FakeInDoc:\n        def bogus(self): pass\n        \"\"\"\n        self.x = 1\n")
	for i := 0; i < methods; i++ {
		fmt.Fprintf(&b, "    def m%d(self):\n", i)
		if refOther != "" && i == 0 {
			fmt.Fprintf(&b, "        return %s()\n", refOther)
		}
		for l := 0; l < bodyLines; l++ {
			b.WriteString("        v = 1\n")
		}
	}
	return b.String()
}

func genTSClass(name string, methods int, bodyLines int, refOther string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "export class %s {\n", name)
	b.WriteString("  // class CommentFake { foo() {} }\n")
	b.WriteString("  private note = `template ${1 + 2} class StringFake {}`;\n")
	for i := 0; i < methods; i++ {
		fmt.Fprintf(&b, "  async m%d(): Promise<void> {\n", i)
		if refOther != "" && i == 0 {
			fmt.Fprintf(&b, "    const x = new %s();\n", refOther)
		}
		for l := 0; l < bodyLines; l++ {
			b.WriteString("    const v = 1;\n")
		}
		b.WriteString("  }\n")
	}
	b.WriteString("}\n")
	return b.String()
}

func hasRule(viols []model.Violation, rule string) bool {
	for _, v := range viols {
		if v.Rule == rule {
			return true
		}
	}
	return false
}

func TestZeroTargetsFailsClosed(t *testing.T) {
	cfg := config.Default()
	rep := analyze.Analyze(nil, cfg)
	viols := analyze.ScanViolations(rep, cfg)
	if !hasRule(viols, "zero-targets") {
		t.Fatalf("expected zero-targets violation, got %+v", viols)
	}
}

func TestGoAllRulesAndDelegationExclusion(t *testing.T) {
	cfg := config.Default()
	cfg.Caps.CmdLOC = 50
	cfg.Caps.FileLOC = 100
	cfg.Caps.TestOnlyLOC = 20
	cfg.Caps.ParallelLOC = 20
	cfg.ForbidImports = []config.ImportRule{
		{From: "integrations/**", To: "internal/legacy/**", Reason: "no legacy dep"},
	}

	files := []model.SourceFile{
		{Path: "go.mod", Data: []byte("module example.com/app\n")},
		{Path: "cmd/app/main.go", Data: []byte("package main\nimport \"example.com/app/internal/store\"\nfunc main() { _ = &store.PGStore{} }\n" + strings.Repeat("// pad\n", 55))},
		// Parallel pair: PGStore (prod used) <-> MemStore (test-only!)
		{Path: "internal/store/pg.go", Data: []byte(genGoMethods("store", "PGStore", 6, 3))},
		{Path: "internal/store/mem.go", Data: []byte(genGoMethods("store", "MemStore", 6, 3))},
		{Path: "internal/store/store_test.go", Data: []byte("package store\nimport \"testing\"\nfunc TestMem(t *testing.T) { _ = &MemStore{} }\n")},
		// Delegation pair: Service holds Repo — MUST NOT trigger parallel-impl!
		{Path: "internal/svc/svc.go", Data: []byte(strings.Replace(genGoMethods("svc", "Service", 6, 3), "struct{}", "struct{ r *Repo }", 1) + "\n" + strings.Replace(genGoMethods("svc", "Repo", 6, 3), "package svc\n", "", 1))},
		// Unwired internal package
		{Path: "internal/dead/dead.go", Data: []byte("package dead\nfunc Unused() {}\n")},
		// Forbidden import
		{Path: "integrations/foo/foo.go", Data: []byte("package foo\nimport _ \"example.com/app/internal/legacy\"\n")},
		{Path: "internal/legacy/leg.go", Data: []byte("package legacy\nfunc Old() {}\n")},
	}

	rep := analyze.Analyze(files, cfg)
	viols := analyze.ScanViolations(rep, cfg)

	for _, want := range []string{"cmd-loc", "test-only-prod", "parallel-impl", "unwired-pkg", "forbid-import"} {
		if !hasRule(viols, want) {
			t.Errorf("expected rule %q to fire, violations=%+v", want, viols)
		}
	}
	for _, p := range rep.Parallels {
		if p.Dir == "internal/svc" {
			t.Errorf("delegation pair Service->Repo should not be flagged as parallel: %+v", p)
		}
	}
}

func TestPythonRulesAndDelegationExclusion(t *testing.T) {
	cfg := config.Default()
	cfg.Caps.GodMethods = 8
	cfg.Caps.FileLOC = 120
	cfg.Caps.TestOnlyLOC = 20
	cfg.Caps.ParallelLOC = 20
	cfg.ForbidImports = []config.ImportRule{
		{From: "juniper/**", To: "legacy/**", Reason: "juniper must stay isolated"},
	}

	files := []model.SourceFile{
		{Path: "juniper/app.py", Data: []byte("from legacy.old import run\nfrom store.pg import PGStore\n\ndef main():\n    return PGStore()\n")},
		{Path: "store/pg.py", Data: []byte(genPyClass("PGStore", 9, 2, ""))},
		{Path: "store/mem.py", Data: []byte(genPyClass("MemStore", 6, 3, ""))},
		{Path: "store/test_store.py", Data: []byte("from store.mem import MemStore\ndef test_mem():\n    MemStore()\n")},
		// Delegation pair: Service delegates to Repo -> not parallel
		{Path: "svc/service.py", Data: []byte(genPyClass("Service", 6, 3, "Repo"))},
		{Path: "svc/repo.py", Data: []byte(genPyClass("Repo", 6, 3, ""))},
		{Path: "svc/main.py", Data: []byte("from svc.service import Service\nService()\n")},
	}

	rep := analyze.Analyze(files, cfg)
	viols := analyze.ScanViolations(rep, cfg)

	for _, want := range []string{"god-type", "test-only-prod", "parallel-impl", "forbid-import"} {
		if !hasRule(viols, want) {
			t.Errorf("Python expected rule %q to fire, violations=%+v", want, viols)
		}
	}
	for _, p := range rep.Parallels {
		if p.Dir == "svc" {
			t.Errorf("Python delegation pair should not be flagged as parallel: %+v", p)
		}
	}
}

func TestTypeScriptRulesAndDelegationExclusion(t *testing.T) {
	cfg := config.Default()
	cfg.Caps.GodMethods = 8
	cfg.Caps.FileLOC = 120
	cfg.Caps.TestOnlyLOC = 20
	cfg.Caps.ParallelLOC = 20
	cfg.ForbidImports = []config.ImportRule{
		{From: "src/app/**", To: "src/shookie-2.0/core/**", Reason: "import via index.ts only"},
	}

	files := []model.SourceFile{
		{Path: "src/app/page.ts", Data: []byte("import { Engine } from '../shookie-2.0/core/engine';\nimport { PGStore } from '../store/pg';\nexport const s = new PGStore();\n")},
		{Path: "src/store/pg.ts", Data: []byte(genTSClass("PGStore", 9, 2, ""))},
		{Path: "src/store/mem.ts", Data: []byte(genTSClass("MemStore", 6, 3, ""))},
		{Path: "src/store/mem.dom.test.ts", Data: []byte("import { MemStore } from './mem';\nnew MemStore();\n")},
		// Delegation pair
		{Path: "src/svc/service.ts", Data: []byte(genTSClass("Service", 6, 3, "Repo"))},
		{Path: "src/svc/repo.ts", Data: []byte(genTSClass("Repo", 6, 3, ""))},
		{Path: "src/svc/index.ts", Data: []byte("import { Service } from './service';\nexport const svc = new Service();\n")},
	}

	rep := analyze.Analyze(files, cfg)
	viols := analyze.ScanViolations(rep, cfg)

	for _, want := range []string{"god-type", "test-only-prod", "parallel-impl", "forbid-import"} {
		if !hasRule(viols, want) {
			t.Errorf("TS expected rule %q to fire, violations=%+v", want, viols)
		}
	}
	for _, p := range rep.Parallels {
		if p.Dir == "src/svc" {
			t.Errorf("TS delegation pair should not be flagged as parallel: %+v", p)
		}
	}
}

func TestRatchetDiffGrandfathersOldDebtAndBlocksGrowth(t *testing.T) {
	cfg := config.Default()
	cfg.Caps.FileLOC = 50
	cfg.Slack.FileLOC = 20
	cfg.Slack.FreezeLOC = 10
	cfg.Freeze = []config.FreezeRule{{Path: "legacy/old", Reason: "migrating"}}

	baseFiles := []model.SourceFile{
		{Path: "legacy/old/a.ts", Data: []byte(strings.Repeat("export const x = 1;\n", 10))},
		{Path: "src/big.py", Data: []byte(strings.Repeat("x = 1\n", 60))},
	}
	baseRep := analyze.Analyze(baseFiles, cfg)

	// Unchanged debt passes ratchet diff!
	if v := analyze.Diff(baseRep, baseRep, cfg); len(v) != 0 {
		t.Fatalf("unchanged legacy debt should pass diff, got %+v", v)
	}

	// Small bugfix within per-PR slack (+5 lines) passes cleanly!
	smallFixFiles := []model.SourceFile{
		{Path: "legacy/old/a.ts", Data: []byte(strings.Repeat("export const x = 1;\n", 15))},
		{Path: "src/big.py", Data: []byte(strings.Repeat("x = 1\n", 65))},
	}
	if v := analyze.Diff(baseRep, analyze.Analyze(smallFixFiles, cfg), cfg); len(v) != 0 {
		t.Fatalf("small bugfix within slack should pass diff, got %+v", v)
	}

	// Growing frozen path (>10) + growing over-cap file (>20) + brand-new big file (>50) all fail!
	headFiles := []model.SourceFile{
		{Path: "legacy/old/a.ts", Data: []byte(strings.Repeat("export const x = 1;\n", 25))},
		{Path: "src/big.py", Data: []byte(strings.Repeat("x = 1\n", 90))},
		{Path: "src/brandnew.py", Data: []byte(strings.Repeat("y = 1\n", 55))},
	}
	headRep := analyze.Analyze(headFiles, cfg)
	viols := analyze.Diff(baseRep, headRep, cfg)
	if !hasRule(viols, "freeze") || !hasRule(viols, "file-loc") {
		t.Fatalf("expected freeze and file-loc violations, got %+v", viols)
	}

	// Waiver suppresses targeted violation cleanly.
	cfg.Waivers = []config.Waiver{
		{Rule: "file-loc", Target: "src/big.py", Reason: "temporary"},
		{Rule: "file-loc", Target: "src/brandnew.py", Reason: "temporary"},
	}
	viols2 := analyze.Diff(baseRep, headRep, cfg)
	if hasRule(viols2, "file-loc") || !hasRule(viols2, "freeze") {
		t.Fatalf("expected waiver to suppress only file-loc, got %+v", viols2)
	}
}

func genGDScript(className string, methods int, bodyLines int) string {
	var b strings.Builder
	if className != "" {
		fmt.Fprintf(&b, "class_name %s\n", className)
	}
	b.WriteString("extends Node\n")
	b.WriteString("# func ignored_comment():\n")
	for i := 0; i < methods; i++ {
		if i == methods-1 {
			fmt.Fprintf(&b, "static func m%d():\n", i)
		} else {
			fmt.Fprintf(&b, "func m%d():\n", i)
		}
		for l := 0; l < bodyLines; l++ {
			b.WriteString("\tvar v = 1\n")
		}
	}
	return b.String()
}

func TestGDScriptAndCPP(t *testing.T) {
	cfg := config.Default()
	cfg.Caps.GodMethods = 8
	cfg.Caps.FileLOC = 30

	gdProd := genGDScript("PlayerController", 8, 3) // >30 LOC, 8 methods
	gdTest := "extends Node\nfunc test_jump():\n\tvar x = 1\n"
	gdTest2 := "extends Node\nfunc check():\n\tvar y = 2\n"
	cppProd := "int add(int a, int b) {\n    return a + b;\n}\n"
	hProd := "#pragma once\nint add(int a, int b);\n"
	cppTest := "int main() {\n    return 0;\n}\n"

	files := []model.SourceFile{
		{Path: "scripts/player.gd", Data: []byte(gdProd)},
		{Path: "scripts/test_player.gd", Data: []byte(gdTest)},
		{Path: "scripts/player_test.gd", Data: []byte(gdTest2)},
		{Path: "native/math.cpp", Data: []byte(cppProd)},
		{Path: "native/math.h", Data: []byte(hProd)},
		{Path: "native/math_test.cpp", Data: []byte(cppTest)},
	}

	rep := analyze.Analyze(files, cfg)
	viols := analyze.ScanViolations(rep, cfg)

	if rep.ProdLOCByLang[model.LangGD] != 35 {
		t.Errorf("got GD prod LOC %d, want 35", rep.ProdLOCByLang[model.LangGD])
	}
	if rep.ProdLOCByLang[model.LangCPP] != 5 {
		t.Errorf("got CPP prod LOC %d, want 5", rep.ProdLOCByLang[model.LangCPP])
	}
	if rep.TestLOC != 9 {
		t.Errorf("got test LOC %d, want 9", rep.TestLOC)
	}
	if rep.DirLOC["scripts"] != 35 || rep.DirLOC["native"] != 5 {
		t.Errorf("unexpected DirLOC: %+v", rep.DirLOC)
	}
	if !hasRule(viols, "file-loc") {
		t.Errorf("expected file-loc violation, got %+v", viols)
	}
	if !hasRule(viols, "god-type") {
		t.Errorf("expected god-type violation, got %+v", viols)
	}
	if len(rep.GodTypes) != 1 || rep.GodTypes[0].Name != "PlayerController" || rep.GodTypes[0].Lang != model.LangGD {
		t.Errorf("unexpected GodTypes: %+v", rep.GodTypes)
	}
}

func TestGDScriptLifecycleHooksAndDoubleSpaceFunc(t *testing.T) {
	cfg := config.Default()
	cfg.Caps.ParallelLOC = 100
	cfg.Caps.GodMethods = 3

	hookScript := func(className string, extra string) string {
		var b strings.Builder
		fmt.Fprintf(&b, "class_name %s\nextends Node\n", className)
		for _, hook := range []string{"_ready", "_process", "_physics_process", "_input", "_unhandled_input"} {
			fmt.Fprintf(&b, "func %s():\n", hook)
			for i := 0; i < 30; i++ {
				b.WriteString("\tvar v = 1\n")
			}
		}
		b.WriteString(extra)
		return b.String()
	}

	files := []model.SourceFile{
		{Path: "scripts/player.gd", Data: []byte(hookScript("Player", ""))},
		{Path: "scripts/enemy.gd", Data: []byte(hookScript("Enemy", ""))},
		{Path: "scripts/spaced.gd", Data: []byte("class_name Spaced\nextends Node\nfunc  foo():\n\tpass\nfunc  bar():\n\tpass\nstatic func  baz():\n\tpass\n")},
	}

	rep := analyze.Analyze(files, cfg)
	if len(rep.Parallels) != 0 {
		t.Errorf("expected 0 parallel-impl for Godot lifecycle hooks, got %+v", rep.Parallels)
	}
	if len(rep.GodTypes) != 1 || rep.GodTypes[0].Name != "Spaced" || rep.GodTypes[0].Methods != 3 {
		t.Errorf("expected only Spaced with 3 double-spaced methods, got %+v", rep.GodTypes)
	}
}
