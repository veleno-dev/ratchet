# ratchet

Zero-dependency architectural bloat ratchet for **Go**, **TypeScript/JS**, and **Python**.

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
# PR CI gate — fails only on regressions against base ref
# Formats: text (default), json, agent (actionable fix list), github (annotations + step summary)
# Pass --fail-on-warn to exit 1 when warnings (e.g. quality rules in warn mode) are reported.
ratchet diff --base origin/main --format github

# Snapshot audit (fails on any error; pass --fail-on-warn to fail on warnings too)
ratchet scan .

# Sliding-window cumulative bloat & churn check across last N merges or duration
ratchet window --commits 15 --format github
ratchet window --since 14d --format github

# Git history velocity, moving average, acceleration & deletion ratio
ratchet replay --step 10 --limit 100 --ma 3 --format json .

# Standalone offline HTML trend dashboard (single repo)
ratchet replay --step 10 --limit 0 --check window --format html . > report.html

# Compare multiple replay JSON files in one offline HTML dashboard
ratchet chart --out compare.html repo1.json repo2.json

# Replay sliding-window checks over full history (--limit 0 = full history)
ratchet replay --check window --since 14d --step 10 --limit 0 .

# Print, write, or verify a compact contract digest block (e.g. in AGENTS.md)
ratchet digest
ratchet digest --write AGENTS.md
ratchet digest --check AGENTS.md
```

## Rules

| Rule | Languages | What it blocks |
|---|---|---|
| `cmd-loc` | Go | `cmd/*` binary prod LOC above cap (default `1000`) |
| `file-loc` | Go, TS, Py | Single prod file above cap (default `800`) |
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
| `file-hygiene` | Go | Junk-drawer filenames (`util.go`, `helpers.go`, etc.) or mixed naming conventions (default `error`) |
| `code-golf` | Go | `map[bool]...{...}[...]`, vowelless 2–4 char names, or unrelated multi-assignments (default `error`) |
| `func-complexity` | Go | Production function cognitive complexity above cap (default `warn`) |
| `func-params` | Go | Production function parameter count above cap (default `warn`) |
| `func-tail` | Go | Production function LOC tail (`p95`/`p99`) growth or new oversized function (default `warn`) |
| `ast-clone` | Go | Structurally identical AST blocks across files above token threshold (default `warn`) |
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
# Defaults: forbidden_suffix, telescoping_wrapper, file_hygiene, code_golf = error; others = warn.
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
  tail_min_funcs: 20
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
