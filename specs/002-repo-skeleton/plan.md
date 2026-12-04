# 002 — Plan

## Modules and layers touched

All six modules and the shared packages are created empty:

- `internal/<module>/module.go` and `internal/<module>/{domain,app,ports,adapters}/doc.go`
- `internal/shared/{kernel,config,observability,database,httpserver}/doc.go`
- `cmd/aion/main.go`, with an empty `main`

## Domain changes (entities, states, errors)

None.

## Ports (new/changed interfaces)

None.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

None.

## Data changes (migrations)

None.

## API / contract changes (openapi.yaml, proto)

None.

## Project files

| File | Content |
|---|---|
| `go.mod` | module `github.com/Morraban-Grid/aion-grid`, `go 1.27.4` |
| `Makefile` | `help` (default, built from the `##` comment of each target); `build` (`go build ./...`, then `bin/aion`); `test` (`go test ./...`, then the Python checks in `tests/docs` and `tests/repo`) |
| `.env.example` | the §12 variables, each commented out with its documented default |
| `.gitignore` | `.env`, `/bin/`, `__pycache__/` |
| `LICENSE` | MIT, `Copyright (c) 2026 Morraban-Grid` |
| `README.md` | what the project is, work-in-progress notice, requirements, `make` commands, links to `docs/` |

## Dependencies added (exact versions, license)

No third-party libraries. Build tools: Go 1.27.4 (BSD-3-Clause), GNU Make 4.3 (GPL-3.0),
system Python 3.12.3 (PSF) for the checks.

## Observability (metrics, logs, spans)

None: there is no running component yet.

## Test plan (unit / integration / contract / E2E per AC)

Checks live in `tests/repo/test_skeleton.py` (Python standard library, like spec 001) and run
through `make test`.

| AC | Test | What it asserts |
|---|---|---|
| AC-002-01 | `test_ac_002_01_make_help` | `make` and `make help` succeed and describe the three targets |
| AC-002-02 | `test_ac_002_02_build` | `make build` succeeds twice and creates `bin/aion`; `go.mod` has the module and version |
| AC-002-03 | `test_ac_002_03_binary_exits_zero` | `bin/aion` exits with code 0 |
| AC-002-04 | `test_ac_002_04_make_test` | `make test` succeeds; the nested run skips this test to avoid recursion |
| AC-002-05 | `test_ac_002_05_layout` | Every listed package directory has its Go file |
| AC-002-06 | `test_ac_002_06_env_example` | Names and defaults match the §12 table; every line is empty or a comment |
| AC-002-07 | `test_ac_002_07_gitignore` | `git check-ignore` ignores `.env` and `bin/aion`, not `.env.example` |
| AC-002-08 | `test_ac_002_08_license` | MIT text with the expected copyright line |
| AC-002-09 | `test_ac_002_09_readme` | Description, work-in-progress notice, requirements, commands and `docs/` links are present |

The checks are not run on a freshly cloned copy automatically until CI exists (spec 004).

## Commits and merge

On branch `chore/002-repo-skeleton`:

1. `docs: add spec, plan and tasks for 002`
2. `test(repo): add skeleton verification`
3. `build: add repository skeleton`

Push and pull request are confirmed with the owner. The owner merges with squash.

## Risks and rollback

- Empty packages could look like finished modules: the README states the project is work in progress.
- Rollback: delete the branch.
