# ratchet

Pure-Go (`CGO_ENABLED=0`) architectural bloat ratchet for **Go**, **TypeScript/JS**, **Python**, **GDScript**, and **C/C++**.

Existing debt is grandfathered. Pull requests fail only when architectural debt grows, a frozen legacy path gains lines, or a new boundary violation is introduced.

## Install

```sh
go install github.com/veleno-dev/ratchet/cmd/ratchet@latest
```

## GitHub Action

```yaml
- uses: actions/checkout@v4
  with:
    fetch-depth: 0
- uses: veleno-dev/ratchet@v0.1.0
```

Runs `ratchet diff --base origin/${{ github.base_ref }} --format github` on pull requests, emitting inline annotations and a `$GITHUB_STEP_SUMMARY` fix list for humans and agents.

## Commands

```sh
# Interactive linter & CI setup (git repos only; detects from tracked files only, idempotent)
ratchet setup [dir]
ratchet setup --yes --dry-run [dir]
ratchet setup --yes --install-deps [dir]
ratchet setup --only ratchet,go-vet,ts-eslint [dir]

# Run detected project linters (go-fmt, go-vet, golangci-lint, eslint/oxlint/biome, ruff, gdlint, actionlint)
ratchet lint [dir]
ratchet lint --fix [dir]
ratchet lint --list [dir]

# Local interactive web UI
ratchet ui [dir]
ratchet ui --addr 127.0.0.1:0 [dir]

# PR CI gate — fails only on regressions against base ref
# Formats: text (auto-pretty ANSI on TTY, plain in pipes), pretty, summary, plain, json, agent, github
ratchet diff --base origin/main --format github

# Snapshot audit (binary PASS/FAIL)
ratchet scan .

# Sliding-window cumulative bloat & churn check across last N merges or duration
ratchet window --commits 15 --format github
ratchet window --since 14d --format github

# Tree-order git history waterfall (36 base36 channels 0..z, zoom with --channels)
ratchet waterfall --step 1 .
ratchet waterfall --step 1 --channels a-f .

# Standalone offline HTML trend dashboard (single repo)
ratchet waterfall --step 10 --limit 0 --check window --format html . > report.html

# Compare multiple waterfall JSON files in one offline HTML dashboard
ratchet chart --out compare.html repo1.json repo2.json

# Sliding-window checks over full history (--limit 0 = full history)
ratchet waterfall --check window --since 14d --step 10 --limit 0 .

# Print, write, or verify a compact contract digest block (e.g. in AGENTS.md)
ratchet digest
ratchet digest --write AGENTS.md
ratchet digest --check AGENTS.md
```

## Rules

| Rule | Languages | What it blocks |
|---|---|---|
| `cmd-loc` | Go | `cmd/*` binary prod LOC above cap (default `1000`) |
| `file-loc` | Go, TS, Py | Single prod file above cap (default `800`; `.tsx`/`.jsx` default `250`) |
| `god-type` | Go, TS, Py | Struct/class above method/file cap (default `30` methods / `15` in `cmd/*`) |
| `test-only-prod` | Go, TS, Py | Non-test type with `0` prod refs and `>0` test refs (`>=150` LOC) |
| `parallel-impl` | Go, TS, Py | Sibling non-delegating implementations sharing `>=60%` of `>=5` methods (`>=150` LOC each) |
| `unwired-pkg` | Go | `internal/*` package unreachable from any `main` package |
| `freeze` | Go, TS, Py | Any prod LOC growth under a frozen legacy prefix |
| `protect-file` | Go, TS, Py | Disallowed prod file outside `allow_files` in a protected scope (zero slack) |
| `protect-files` | Go, TS, Py | Prod file count exceeding `max_files` in a protected scope (zero slack) |
| `protect-loc` | Go, TS, Py | Prod LOC exceeding `max_loc` in a protected scope (zero slack) |
| `forbid-import` | Go, TS, Py | Forbidden import edge matching `from` -> `to` globs |
| `forbidden-suffix` | Go | Types ending in `Iface`/`Interface`/`Impl`/`Helper`/`Util` or struct fields ending in `JSON` (default `error`) |
| `test-name` | Go | Overlong or prose-sentence `Test*` names (default `warn`) |
| `telescoping-wrapper` | Go | `<A>With<Rest>` wrappers delegating directly to `<A>` (default `error`) |
| `file-hygiene` | Go, TS, Py | Junk-drawer filenames (`utils.*`, `helpers.*`, `common.*`, `types.*`, etc.) or mixed naming styles (default `error`) |
| `code-golf` | Go, TS, Py | Vowelless 2–4 char names, semicolon packing, nested ternary / `map[bool]` hacks, Go multi-assign (default `error`) |
| `func-complexity` | Go, TS, Py | Production function cognitive complexity above cap (default `warn`) |
| `func-params` | Go, TS, Py | Production function parameter count above cap (default `warn`) |
| `func-tail` | Go, TS, Py | New or growing oversized production function (`>new_func_loc`) or repo `p95`/`p99` growth (default `warn`) |
| `ast-clone` | Go, TS, Py | Structurally identical code blocks across or within files above token threshold (default `warn`) |
| `silent-catch` | Go, TS, Py | Empty `catch {}` / `except: pass` / `if err != nil {}`, silent `recover()`, or discarded Go call errors (default `warn`) |
| `suppress-growth` | Go, TS, Py | New linter or typechecker suppression comments (`//nolint`, `eslint-disable`, `@ts-ignore`, `# noqa`, `# type: ignore`) (default `warn`) |
| `tsx-components-per-file` | TSX/JSX | More than one JSX component declared in a single file (default `warn`) |
| `tsx-component-loc` | TSX/JSX | JSX component exceeding `max_component_loc` (default `100`, `warn`) |
| `tsx-mixed-logic` | TSX/JSX | Top-level non-component helper/parser function `>= max_mixed_logic_loc` mixed into a JSX component file (default `warn`) |
| `ts-callback-depth` | TS/JS | Deeply nested callbacks/closures `>= max_callback_depth` (default `3`, `warn`) |
| `tsx-hook-sprawl` | TSX/JSX | Component exceeding state hooks (`6`) or effect hooks (`3`) cap (default `warn`) |
| `ts-any-leak` | TS | Explicit `: any` or `as any` escape hatches (default `warn`) |
| `ts-export-sprawl` | TS/JS | Single module exporting more than `max_ts_exports` symbols (default `15`, `warn`) |
| `py-nested-def` | Python | Oversized (`>=8` LOC) or multiple nested `def` inside one function (default `warn`) |
| `py-monkey-patch` | Python | Runtime patching of foreign `._priv = ...` or `MethodType(...)` (default `warn`) |
| `py-inline-import` | Python | `import` / `from ... import` inside a function body (default `warn`) |
| `py-kwargs-soup` | Python | Untyped `*args, **kwargs` passthrough (non-decorator) or `**kwargs` dict unpacking (default `warn`) |
| `py-broad-except` | Python | Bare `except:` or `except Exception:` without re-raising (default `warn`) |
| `py-top-level-sprawl` | Python | More than `max_py_top_level` executable top-level statements outside functions (default `25`, `warn`) |
| `near-duplicate` | All | Non-test prod files with normalized-line similarity above threshold (default `warn`) |
| `pkg-hub` | Go | Internal package with both fan-in and fan-out at or above threshold (default `warn`) |
| `pkg-island` | Go | Package with disconnected prod file components (default `warn`) |
| `file-import-weight` | Go | Prod file using more distinct imported symbols than cap (default `warn`) |
| `churn-hotspot` | All | Frequently churned file with high cognitive complexity or size (default `warn`) |
| `temp-spike` | All | Existing file with sudden recent commit spike (default `warn`) |
| `temporal-coupling` | All | Files co-changing frequently without a code/import edge (default `warn`) |
| `ref-drop` | All | Existing type/file whose inbound prod refs drop sharply to <= 1 (default `warn`) |
| `ref-explosion` | All | Brand-new type/file with high inbound prod fan-in (default `warn`) |
| `must-be-in-sync` | All | Changing one path in a sync group without updating its peer(s) (default `warn`) |
| `changed-with` | All | Changing `when` path without updating `expect` path (default `warn`) |
| `append-only` | All | Modifying existing bytes or deleting an existing append-only file (default `error`) |
| `contract-digest` | All | Stale marked contract block in `AGENTS.md` (opt-in, `warn`) |
| `stale-bless` | All | `bless` entry whose commit does not match head or parent SHA (`warn`) |
| `zero-targets` | All | Fail-closed when zero source files are scanned |

## Configuration (`ratchet.yaml`)

Optional — works out of the box with defaults.

```yaml
version: 1

exclude:
  - "gen/**"

caps:
  cmd_loc: 1000
  cmd_methods: 15
  god_methods: 30
  god_files: 4
  file_loc: 800
  file_loc_tsx: 250
  file_loc_jsx: 250
  test_only_loc: 150
  parallel_loc: 150

# Per-PR bugfix margin for existing over-cap items (set to 0 for strict zero-growth).
# Brand-new files/god-types/test-only/parallel/forbidden-imports always fail immediately.
slack:
  file_loc: 50
  cmd_loc: 60
  god_methods: 3
  freeze_loc: 15

# Sliding-window cumulative check (catches death-by-a-thousand-cuts across PRs)
window:
  commits: 15
  # since: "14d" # optional time window (supports d, w, and Go durations)
  max_added: 8000
  min_del_pct: 10
  file_growth: 100
  cmd_growth: 120
  freeze_growth: 30
  churn_commits: 4
  max_new_dirs: 8
  god_methods: 6

# Go & cross-language quality rules (mode and per-rule overrides accept "warn", "error", or "off")
# Defaults: deterministic AST/structure rules = error; git-history/ref-delta signals = warn.
quality:
  # mode: warn
  # forbidden_suffix: error
  # test_name: warn
  # telescoping_wrapper: error
  # file_hygiene: error
  # code_golf: error
  # func_complexity: warn
  # func_params: warn
  # func_tail: warn
  # ast_clone: warn
  # near_duplicate: warn
  # pkg_hub: warn
  # pkg_island: warn
  # file_import_weight: warn
  # churn_hotspot: warn
  # temp_spike: warn
  # temporal_coupling: warn
  # ref_drop: warn
  # ref_explosion: warn
  max_test_chars: 50
  max_test_words: 7
  max_test_run_words: 5
  max_cognitive: 18
  max_params: 5
  new_func_loc: 90
  func_loc_slack: 10
  tail_min_funcs: 20
  max_component_loc: 100
  max_components_per_file: 1
  max_mixed_logic_loc: 25
  max_callback_depth: 3
  max_state_hooks: 6
  max_effect_hooks: 3
  max_ts_exports: 15
  max_py_top_level: 25
  clone_min_tokens: 45
  near_dup_pct: 85
  near_dup_min_lines: 25
  hub_min_fan_in: 5
  hub_min_fan_out: 5
  island_min_files: 4
  max_file_import_syms: 40
  history_commits: 50
  hotspot_min_churn: 8
  hotspot_min_cognitive: 20
  temp_spike_recent: 10
  temp_spike_min_recent: 4
  coupling_min_commits: 5
  coupling_min_pct: 60
  coupling_max_commit_files: 30
  ref_drop_min_base: 8
  ref_explosion_min: 12

freeze:
  - path: "legacy/old-service"
    reason: "Migrating to v2"

forbid_imports:
  - from: "integrations/**"
    to: "legacy/**"
    reason: "Keep integrations isolated"

protect:
  - path: "cmd/*"
    allow_files: ["main.go"]
    max_files: 1
    max_loc: 300
    reason: "Keep cmd entrypoints thin"
  - path: "internal/core"
    allow_files:
      - "engine.go"
      - "types.go"
    max_files: 2
    max_loc: 400
    reason: "Lock core package size"

must_be_in_sync:
  - paths: ["api/openapi.yaml", "internal/api/**"]
    mode: warn
    reason: "Keep API spec and handlers aligned"

changed_with:
  - when: "internal/schema/**"
    expect: "migrations/**"
    mode: warn
    reason: "Schema changes require a migration"

append_only:
  - path: "migrations/**"
    mode: error
    reason: "Migrations are immutable once merged"

bless:
  - rule: "must-be-in-sync"
    target: "api/openapi.yaml, internal/api/**"
    commit: "abcdef1"
    reason: "Internal-only refactor"

waivers:
  - rule: "file-loc"
    target: "internal/engine/loop.go"
    reason: "Tracked in split refactor"
```

Every waiver requires a non-empty `reason`. Commit-scoped overrides can also be placed in a commit message trailer: `Ratchet-Bless: <rule> <target> <reason>`.
