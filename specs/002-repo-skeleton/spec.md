# 002 — Repository skeleton

Status: Done
Phase: 0 · Requirements: NFR-014, NFR-015 · ADRs: ADR-0006, ADR-0007, ADR-0008, ADR-0009, ADR-0054, ADR-0067

## Context and goal

The repository only holds documentation. This feature adds the minimum base on which every later
spec builds: the Go module, the module folders, a Makefile and the basic project files.

## Scope

In scope:

- `go.mod` with module `github.com/Morraban-Grid/aion-grid`, pinned to Go 1.27.4.
- `cmd/aion/main.go`: a program that builds, does nothing and exits successfully.
- The six modules (`tasks`, `scheduling`, `execution`, `audit`, `identity`, `platform`), each with
  `domain`, `app`, `ports` and `adapters` packages, and `module.go`.
- The shared packages `kernel`, `config`, `observability`, `database` and `httpserver` under
  `internal/shared/`.
- Each of these packages holds only a package comment; no behaviour.
- `Makefile` with the targets `help` (default), `build` and `test`.
- `.env.example`, `.gitignore`, `LICENSE` (MIT) and `README.md`.

Out of scope:

- Subcommands and health endpoints (spec 007).
- `make setup` and Git hooks (spec 003). CI and linters (spec 004).
- Other Makefile targets, and folders such as `api/`, `proto/`, `db/`, `web/`, `workers/` and
  `deploy/`: each is added by the spec that first needs it.
- Reading or validating configuration (spec 006).
- Any third-party Go dependency.

## User stories

- As the project owner, I want to run `make help`, so that I know which commands exist.
- As Claude Code, I want the module folders in place, so that later code has a defined home.

## Acceptance criteria

- AC-002-01 — Given a clean clone, when `make help` or `make` runs, then it succeeds and lists `help`, `build` and `test`, each with a description.
- AC-002-02 — Given Go 1.27.4, when `make build` runs, then every package compiles and the `aion` binary is created in `bin/`.
- AC-002-03 — Superseded by AC-007-01: run without a role, the binary now exits with an error.
- AC-002-04 — Given a clean clone, when `make test` runs, then all Go tests and the documentation checks pass.
- AC-002-05 — Given the layout of §16 and §7, when the repository is inspected, then every module and shared package listed in this spec exists.
- AC-002-06 — Given the §12 table, when `.env.example` is read, then it names every `AION_` variable of the table, commented out, with its documented default, and contains no secret.
- AC-002-07 — Given `.gitignore`, when `.env` or `bin/` exist, then Git ignores them, and `.env.example` is not ignored.
- AC-002-08 — Given the repository root, when `LICENSE` is read, then it is the MIT license with year 2026 and `Morraban-Grid` as copyright holder.
- AC-002-09 — Given `README.md`, when it is read, then it states what Aion-Grid is, that it is work in progress, the requirements to build it, the available `make` commands and links to `docs/`.

## Edge cases and errors

- `.env.example` leaves values commented out because the exact value format of some variables (for example the rate limit) is defined in spec 006.
- Running `make build` twice must succeed.
- The README must not present planned features as already available.

## Non-functional notes

- Linux and WSL2 are verified locally. macOS is not verified in this spec.
- No AI attribution in any file or commit.

## Traceability

| AC | Requirement | Test(s) |
|---|---|---|
| AC-002-01 | NFR-015 | `test_ac_002_01_make_help` |
| AC-002-02 | ADR-0067 | `test_ac_002_02_build` |
| AC-002-03 | ADR-0008 | superseded by AC-007-01 |
| AC-002-04 | NFR-015 | `test_ac_002_04_make_test` |
| AC-002-05 | ADR-0007, ADR-0009 | `test_ac_002_05_layout` |
| AC-002-06 | §12 | `test_ac_002_06_env_example` |
| AC-002-07 | §13 | `test_ac_002_07_gitignore` |
| AC-002-08 | ADR-0054 | `test_ac_002_08_license` |
| AC-002-09 | NFR-014 | `test_ac_002_09_readme` |

## Open questions

None.
