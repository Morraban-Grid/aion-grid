# 003 — Plan

## Modules and layers touched

None. This feature only changes developer tooling.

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

## Changes

| File | Change |
|---|---|
| `Makefile` | new `setup` target: `chmod +x` on both hooks, `git config core.hooksPath .githooks` |
| `.githooks/commit-msg` | content unchanged; committed as executable |
| `.githooks/pre-commit` | new POSIX shell script |
| `README.md` | `make setup`, gitleaks requirement and install command |
| `tests/repo/test_hooks.py` | new checks |

The `pre-commit` hook:

1. Looks for `gitleaks` in `PATH`, then in `$(go env GOPATH)/bin`.
2. If it is not found, prints the install command and exits with an error.
3. Runs `gitleaks git --pre-commit --staged --redact --verbose --no-banner`, which scans only the
   staged changes, names the file of each finding and hides the secret.

## Dependencies added (exact versions, license)

gitleaks 8.30.1 (MIT), installed with
`go install github.com/zricethezav/gitleaks/v8@v8.30.1`. It is already installed on the owner's
machine. The hook does not verify the installed version, because a `go install` build does not
report it.

## Observability (metrics, logs, spans)

None.

## Test plan (unit / integration / contract / E2E per AC)

`tests/repo/test_hooks.py`, run by `make test`. Each test that needs Git works in a temporary
repository holding copies of `Makefile` and `.githooks`, with the user's global Git configuration
ignored.

| AC | Test | What it asserts |
|---|---|---|
| AC-003-01 | `test_ac_003_01_make_setup` | Two runs succeed; hooks executable; `core.hooksPath` set |
| AC-003-02 | `test_ac_003_02_trailers_removed` | The hook removes each trailer, keeps other lines, leaves no `.bak` |
| AC-003-03 | `test_ac_003_03_commit_is_clean` | The message of a real commit has no trailer |
| AC-003-04 | `test_ac_003_04_secret_rejected` | Commit fails; output names the file, not the secret |
| AC-003-05 | `test_ac_003_05_clean_commit` | Commit succeeds |
| AC-003-06 | `test_ac_003_06_gitleaks_missing` | With gitleaks unreachable the commit fails with the install command |
| AC-003-07 | `test_ac_003_07_claude_settings` | Both attribution values are empty strings |

From this spec on, `make test` needs gitleaks. The CI of spec 004 will have to install it.

## Commits and merge

On branch `chore/003-git-hooks`:

1. `docs: add spec, plan, tasks and ADR-0070 for 003`
2. `test(repo): add git hook verification`
3. `build: add secret scanning and activate git hooks`

Before commit 3, `make setup` is run in this clone, so that the commit already goes through the
hooks. This changes the local Git configuration of this repository only.

Push and pull request are confirmed with the owner. The owner merges with squash.

## Risks and rollback

- A false positive blocks a commit: add a narrow gitleaks allowlist through a later change; do not
  skip the hook routinely.
- Rollback: `git config --unset core.hooksPath` and delete the branch.
