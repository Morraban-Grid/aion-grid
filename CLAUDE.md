# CLAUDE.md — Aion-Grid

Aion-Grid is a distributed async task orchestration engine (Go 1.27 modular monolith, hexagonal modules, Asynq/Redis 8, PostgreSQL 18, Python 3.14 workers via gRPC, React/TS dashboard, Ory Hydra, Minikube).

## Read first
- `docs/constitution.md` — non-negotiable principles
- `docs/SPEC.md` — FR/NFR requirements, data model, API
- `docs/ARCHITECTURE.md` — modules, layers, flows
- `docs/ROADMAP.md` — spec order
- The current feature folder in `specs/NNN-*/`

## Workflow (Spec-Driven Development)
1. Only work on the spec the owner names. Never implement anything outside an approved `spec.md`.
2. Order: `spec.md` (approval) → `plan.md` (approval) → `tasks.md` → implementation, test-first.
3. If a decision is missing, STOP and ask. Record answers as ADRs in `docs/adr/`.
4. Every acceptance criterion `AC-NNN-xx` must have a test that references it; update the traceability table.
5. Pin exact versions of new dependencies in `plan.md`. Only free/open-source dependencies.

## Architecture rules (CI-enforced)
- `internal/<module>/{domain,app,ports,adapters}`.
- `domain`: stdlib + `internal/shared/kernel` only.
- Modules talk only through another module's public `module.go`.
- Only `adapters` import gin, pgx, asynq, redis, grpc, hydra, otel exporters.
- Composition root: `cmd/aion`.
- PostgreSQL is the source of truth; publish to the broker only through the outbox.
- Task state transitions live only in `internal/tasks/domain`.

## Conventions
- English everywhere. Go: `gofmt`, golangci-lint clean. Python: ruff + mypy. Web: eslint + prettier + strict TS.
- Errors over HTTP: RFC 9457 Problem Details. Pagination: cursor.
- Logs: `slog` JSON with `trace_id`, `task_id`. No `fmt.Println`.
- Generated code (`sqlc`, `oapi-codegen`, `buf`, TS client) is never edited by hand; run `make generate`.
- Time and IDs come from `Clock` / `IDGenerator` ports (UUIDv7).

## Commands
- `make dev` · `make dev-deps` · `make dev-obs`
- `make generate` · `make migrate`
- `make lint` · `make test` · `make test-integration` · `make e2e` · `make load` · `make chaos`
- `make images` · `make k8s-up` · `make k8s-deploy`

## Git
- Branch: `feat/<spec-id>-<slug>`. Conventional Commits with module scope, e.g. `feat(tasks): add cancellation`.
- NEVER add `Co-Authored-By`, "Generated with", session links or any AI attribution to commits, PRs, code or docs.
- Never commit secrets; `.env` is git-ignored.

## Definition of done
All ACs green in CI · coverage gate (≥ 80% domain/app) passes · arch-lint passes · docs and traceability updated · spec status set to Done.
