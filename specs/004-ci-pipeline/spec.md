# 004 — CI pipeline skeleton

Status: In progress
Phase: 0 · Requirements: NFR-007, NFR-009, NFR-014 · ADRs: ADR-0010, ADR-0052, ADR-0055, ADR-0064, ADR-0071, ADR-0072

## Context and goal

All checks currently run only on the owner's machine. This feature runs them on GitHub for every
change, enforces the architecture rules and sets up automated releases and dependency updates, so
that `main` stays releasable.

## Scope

In scope:

- `.github/workflows/ci.yml`, on every pull request and push to `main`, with the jobs `lint-go`
  (golangci-lint), `lint-arch` (go-arch-lint), `test-go` (the checks of `make test`) and `gitleaks`.
- Architecture rules of §7.4 as a go-arch-lint configuration.
- `make lint`: runs golangci-lint and go-arch-lint locally.
- `.github/workflows/release.yml` with release-please.
- `.github/renovate.json`: grouped dependency pull requests, weekly.
- GitHub repository settings: squash merge only, and protection of `main` requiring a pull request
  and a green CI.
- ADR-0071: releases start at `0.1.0`. ADR-0072: Renovate runs as the free GitHub App, installed for this repository only.
- README: `make lint` and the tools it needs.

Out of scope:

- The other jobs of §19.2 (proto, Python, web, generated code, integration, contract, images):
  each is added by the spec that creates the code it checks.
- The coverage gate: there are no statements to measure yet. It is added by the first spec with
  code in `domain/` or `app/`.
- `nightly.yml`, publishing images to GHCR, and the v1.0.0 release (spec 062).

## User stories

- As the project owner, I want every pull request checked automatically, so that broken changes do not reach `main`.
- As the project owner, I want release notes and dependency updates prepared for me, so that I do not do them by hand.

## Acceptance criteria

- AC-004-01 — Given a pull request or a push to `main`, when CI runs, then the four jobs run and succeed on the current code.
- AC-004-02 — Given a package that breaks a rule of §7.4, when `make lint` runs, then it fails and names the violation.
- AC-004-03 — Given the current code, when `make lint` runs, then it succeeds.
- AC-004-04 — Given the workflows, when they are inspected, then every third-party action and tool has an exact pinned version and each workflow requests only the permissions it needs.
- AC-004-05 — Given a push to `main` with a releasable Conventional Commit, when `release.yml` runs, then release-please opens or updates a release pull request.
- AC-004-06 — Given the Renovate configuration, when it is validated, then it is accepted, groups updates and runs weekly.
- AC-004-07 — Given the repository settings, when they are read, then only squash merge is allowed and `main` requires a pull request with the four CI jobs green.

## Edge cases and errors

- A release pull request created with the default GitHub token does not start CI by itself. Closing and reopening it starts CI.
- release-please needs the repository setting that allows GitHub Actions to create pull requests.
- The branch protection is enabled only after the four jobs have run once.
- Empty packages must pass the linters.
- AC-004-01, 05 and 07 depend on GitHub: they are verified on GitHub after the push, not by `make test`.

## Non-functional notes

- Everything used is free for a public repository (NFR-014).
- No secret is added to the repository or to its settings.

## Traceability

| AC | Requirement | Test(s) |
|---|---|---|
| AC-004-01 | §19.2 | to be defined in `plan.md` |
| AC-004-02 | NFR-009 | to be defined in `plan.md` |
| AC-004-03 | NFR-009 | to be defined in `plan.md` |
| AC-004-04 | ADR-0052 | to be defined in `plan.md` |
| AC-004-05 | ADR-0064 | to be defined in `plan.md` |
| AC-004-06 | ADR-0064 | to be defined in `plan.md` |
| AC-004-07 | §19.1 | to be defined in `plan.md` |

## Open questions

None.
