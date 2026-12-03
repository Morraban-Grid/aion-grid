## 19. CI/CD, Git workflow and releases

### 19.1 Git workflow (P50)

- Trunk-based: `main` is always releasable. Short-lived branches `feat/<spec-id>-<slug>`, `fix/...`, `chore/...`.
- PR to `main`, CI green required, squash merge. Branch protection on `main`.
- **Conventional Commits** (`feat:`, `fix:`, `test:`, `docs:`, `refactor:`, `chore:`, `ci:`, `build:`), scope = module (`feat(tasks): add cancellation`).
- No AI attribution trailers (Appendix B).

### 19.2 CI (GitHub Actions, from Phase 0)

`ci.yml` on every PR and push to `main`:
1. `lint-go` (golangci-lint), `lint-arch` (go-arch-lint), `lint-proto` (buf lint + breaking), `lint-python` (ruff, mypy), `lint-web` (eslint, prettier, tsc), `gitleaks`.
2. `generate-check` (generated code is up to date).
3. `test-go` (unit + coverage gate), `test-go-integration` (testcontainers), `test-python`, `test-web`.
4. `contract` (start stack with compose, run Schemathesis).
5. `build-images` (aion, python-worker, web) → Trivy scan → push to GHCR on `main` only.

`nightly.yml`: Playwright E2E, k6 load, chaos tests.
`release.yml`: **release-please** opens release PRs from Conventional Commits; merging tags `vX.Y.Z`, updates `CHANGELOG.md` and publishes versioned images to GHCR.
**Renovate** opens grouped dependency PRs weekly.
CD (Argo CD) is out of scope for v1.

## 20. SDD process and templates

### 20.1 Two levels (P51)

- **Level 1 — project:** constitution, SPEC (FR/NFR), ARCHITECTURE, TESTING, ADRs, ROADMAP. Changes only through an ADR.
- **Level 2 — feature:** `specs/NNN-<slug>/` with `spec.md` (what/why), `plan.md` (how), `tasks.md` (steps). Written just before implementing the feature.

### 20.2 Lifecycle of a feature spec

`Draft → Approved (spec) → Planned (plan approved) → In progress → Done (all ACs green, docs updated)`. Status is written at the top of `spec.md`.

### 20.3 Template — `spec.md`

```markdown
# NNN — <Feature name>
Status: Draft | Approved | Planned | In progress | Done
Phase: <n> · Requirements: FR-xxx, NFR-xxx · ADRs: ADR-xxxx

## Context and goal
<why this feature exists, in 3–5 lines>

## Scope
In scope: …
Out of scope: …

## User stories
- As a <role>, I want <capability>, so that <benefit>.

## Acceptance criteria
- AC-NNN-01 — Given … When … Then …
- AC-NNN-02 — …

## Edge cases and errors
- …

## Non-functional notes
- performance / security / observability expectations

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-NNN-01 | FR-xxx | `TestXxx` |

## Open questions
- (must be empty before approval)
```

### 20.4 Template — `plan.md`

```markdown
# NNN — Plan
## Modules and layers touched
## Domain changes (entities, states, errors)
## Ports (new/changed interfaces)
## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)
## Data changes (migrations)
## API / contract changes (openapi.yaml, proto)
## Dependencies added (exact versions, license)
## Observability (metrics, logs, spans)
## Test plan (unit / integration / contract / E2E per AC)
## Risks and rollback
```

### 20.5 Template — `tasks.md`

```markdown
# NNN — Tasks
- [ ] T1 Write failing tests for AC-NNN-01
- [ ] T2 Implement domain …
- [ ] T3 …
- [ ] Tn Update docs and traceability table
Definition of done: all ACs green in CI, coverage gate passes, docs updated.
```

### 20.6 Template — ADR

```markdown
# ADR-NNNN — <Title>
Status: Accepted | Superseded by ADR-xxxx
Date: YYYY-MM-DD
## Context
## Decision
## Alternatives considered
## Consequences
```
