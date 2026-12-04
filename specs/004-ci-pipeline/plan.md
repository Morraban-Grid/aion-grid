# 004 — Plan

> Changed after approval: Renovate was dropped (ADR-0073). The Renovate items below were not kept.

## Modules and layers touched

No code changes. The architecture rules cover all modules.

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

## Files

| File | Content |
|---|---|
| `.golangci.yml` | golangci-lint v2: default linters plus the `gofmt` formatter |
| `.go-arch-lint.yml` | components and allowed dependencies (below) |
| `Makefile` | `lint` (runs `lint-go` and `lint-arch`) |
| `.github/workflows/ci.yml` | jobs `lint-go`, `lint-arch`, `test-go`, `gitleaks` on `ubuntu-24.04` |
| `.github/workflows/release.yml` | release-please on push to `main` |
| `release-please-config.json`, `.release-please-manifest.json` | type `go`, initial version `0.1.0` |
| `.github/renovate.json` | `config:recommended`, one grouped pull request for non-major updates, Mondays; a rule to also update the tool versions written in the Makefile and workflows |
| `README.md` | `make lint` |

CI details: Go comes from `go.mod`. `test-go` installs gitleaks and runs `make test`. `gitleaks`
scans the whole history. The current history has been scanned locally with no findings.

## Architecture rules

| Component | May depend on |
|---|---|
| `domain` of a module | `shared/kernel` |
| `ports` of a module | its `domain`, `shared/kernel` |
| `app` of a module | its `domain` and `ports`, the `module.go` of other modules, `shared/kernel` |
| `adapters` of a module | its `domain`, `ports` and `app`, `shared/kernel`; third-party libraries |
| `module.go` | the layers of its own module, `shared/kernel` |
| `shared/kernel` | nothing |
| other shared packages | `shared/kernel`; third-party libraries |
| `cmd/aion` | everything |

Third-party libraries are allowed only where the table says so. §7.4 does not mention what `ports`
may import, nor `shared/kernel` for `app`: allowing them is the interpretation proposed here, and
approving this plan approves it.

## Dependencies added (exact versions, license)

| Tool | Version | License |
|---|---|---|
| golangci-lint | v2.15.0 | GPL-3.0 |
| go-arch-lint | v1.19.3 | MIT |
| gitleaks | v8.30.1 | MIT |
| actions/checkout | v7.0.1 (`3d3c42e5aac5ba805825da76410c181273ba90b1`) | MIT |
| actions/setup-go | v7.1.0 (`d8cbb8045d7f43706b9177cceb36c1f91a6644d5`) | MIT |
| googleapis/release-please-action | v5.0.0 (`45996ed1f6d02564a971a2fa1b5860e934307cf7`) | Apache-2.0 |

The linters run with `go run <module>@<version>` from the Makefile. Nothing is installed globally,
so the older golangci-lint on the owner's machine is not replaced. The first run downloads and
compiles them, which takes a few minutes. Both were tried with Go 1.27.4.

## Observability (metrics, logs, spans)

None.

## Test plan (unit / integration / contract / E2E per AC)

| AC | Verification |
|---|---|
| AC-004-01 | on GitHub: the four checks of this pull request succeed |
| AC-004-02 | `test_ac_004_02_violation_detected` in `tests/repo/test_ci.py`: breaks rules in a temporary copy and expects `make lint-arch` to fail |
| AC-004-03 | `test_ac_004_03_lint_passes`: `make lint` succeeds |
| AC-004-04 | `test_ac_004_04_pinned_and_least_privilege`: actions pinned by commit, tools by version, `permissions` declared |
| AC-004-05 | on GitHub: the release workflow succeeds after the merge. No release pull request is expected until the first `feat` or `fix` commit |
| AC-004-06 | `test_ac_004_06_renovate_config` checks the content; on GitHub, the app reports no configuration error |
| AC-004-07 | on GitHub: settings read back with `gh api` |

## GitHub steps (after the code is pushed)

Each change to GitHub is confirmed with the owner at that moment.

1. Open the pull request and check that the four jobs pass.
2. Owner merges with squash.
3. Allow only squash merge; delete branches on merge.
4. Allow GitHub Actions to create pull requests (needed by release-please).
5. Protect `main`: pull request required (no approvals, the owner works alone), the four checks
   required, also for administrators.
6. Owner installs the Renovate app for this repository only.

The results of the GitHub checks are recorded in the spec through a small follow-up pull request,
and the spec is set to Done then.

## Commits

On branch `chore/004-ci-pipeline`:

1. `docs: add spec, plan, tasks and ADRs for 004`
2. `test(repo): add ci verification`
3. `ci: add pipeline, architecture rules, releases and dependency updates`

## Risks and rollback

- A check that passes locally may fail on GitHub: fix it in the same pull request.
- Branch protection could block the owner: it can be removed in the repository settings.
- Rollback: revert the squash commit and remove the protection.
