# Aion-Grid — Master Design Document

> **Status:** Approved design baseline for v1 · **Date:** 2026-12-02
> **Methodology:** Spec-Driven Development (SDD)
> **Audience:** the project owner and Claude Code.
> This document is the single source of truth for every design decision. If something is not written here or in an approved feature spec, it is **not decided** — ask, do not invent.

---

## Table of contents

0. [Bootstrap instructions for Claude Code](#0-bootstrap-instructions-for-claude-code)
1. [Project overview](#1-project-overview)
2. [Constitution (non-negotiable principles)](#2-constitution-non-negotiable-principles)
3. [Technology stack](#3-technology-stack)
4. [Functional requirements](#4-functional-requirements)
5. [Non-functional requirements](#5-non-functional-requirements)
6. [Domain model](#6-domain-model)
7. [Architecture](#7-architecture)
8. [Key flows](#8-key-flows)
9. [Data model (PostgreSQL)](#9-data-model-postgresql)
10. [REST API](#10-rest-api)
11. [gRPC contract (Worker Gateway)](#11-grpc-contract-worker-gateway)
12. [Queues and reliability parameters](#12-queues-and-reliability-parameters)
13. [Security](#13-security)
14. [Observability](#14-observability)
15. [Testing strategy](#15-testing-strategy)
16. [Repository layout](#16-repository-layout)
17. [Local development](#17-local-development)
18. [Kubernetes deployment](#18-kubernetes-deployment)
19. [CI/CD, Git workflow and releases](#19-cicd-git-workflow-and-releases)
20. [SDD process and templates](#20-sdd-process-and-templates)
21. [Architecture Decision Records (index)](#21-architecture-decision-records-index)
22. [Roadmap and feature specs (v1)](#22-roadmap-and-feature-specs-v1)
23. [Out of scope / future work (v2+)](#23-out-of-scope--future-work-v2)
24. [Appendix A — `CLAUDE.md`](#appendix-a--claudemd)
25. [Appendix B — AI attribution guard](#appendix-b--ai-attribution-guard)
26. [Glossary](#glossary)

---

## 0. Bootstrap instructions for Claude Code

This file is delivered as a single document. **The first feature spec (`001-docs-bootstrap`) is to split it into the documentation layout below**, copying content verbatim (no rewriting, no new decisions):

| Section of this document | Target file |
|---|---|
| Appendix A | `CLAUDE.md` (repository root) |
| Appendix B | `.claude/settings.json` and `.githooks/commit-msg` |
| §1, §2 | `docs/constitution.md` |
| §1, §3, §4, §5, §6, §9, §10, §11, §12, §13 | `docs/SPEC.md` |
| §7, §8, §14, §16, §17, §18 | `docs/ARCHITECTURE.md` |
| §15 | `docs/TESTING.md` |
| §19, §20 | `docs/CONTRIBUTING.md` |
| §20 templates | `specs/_templates/spec.md`, `plan.md`, `tasks.md`, `docs/adr/_template.md` |
| §21 (one file per row) | `docs/adr/NNNN-<slug>.md` |
| §22, §23 | `docs/ROADMAP.md` |
| This whole file | keep as `docs/AION-GRID-DESIGN.md` (frozen baseline) |

Rules for Claude Code:

1. Work **one feature spec at a time**, in the order of §22. Never implement anything that is not in an approved `specs/NNN-*/spec.md`.
2. Before implementing a spec: write `spec.md` → owner approves → write `plan.md` → owner approves → write `tasks.md` → implement test-first.
3. If a spec needs a decision not covered here, **stop and ask**. Record the answer as a new ADR.
4. Pin exact versions of every dependency at the moment it is added and record them in the spec's `plan.md`.
5. Never add AI attribution to commits or PRs (see Appendix B).

---

## 1. Project overview

### 1.1 What Aion-Grid is

Aion-Grid is a **distributed asynchronous task orchestration and processing engine**. Client applications submit tasks through a REST API. Aion-Grid persists them, places them in priority queues, distributes them among Go and Python workers, supervises their execution (timeouts, retries, cancellation, worker failure) and records every attempt and result for auditing.

Example workloads: image processing, PDF report generation, sending emails, CSV processing, heavy calculations, data synchronization and scheduled jobs.

### 1.2 Goal

**Portfolio and learning project** (P1). It must demonstrate professional practices: hexagonal architecture, reliability engineering, test automation, observability, CI/CD and Kubernetes. Correctness and clarity are valued over raw scale.

### 1.3 v1 scope summary

- Task submission, querying, cancellation, delayed and recurring (cron) tasks.
- 4 priority queues with weighted scheduling.
- Go workers (via Asynq) and Python workers (via a gRPC Worker Gateway).
- Retries with exponential backoff + jitter, timeouts, Dead Letter Queue, idempotency.
- Worker heartbeats, failure detection, graceful shutdown.
- OAuth2/OIDC with Ory Hydra, own login and consent screens, own user management.
- React dashboard with real-time updates (SSE).
- Full observability (metrics, logs, traces).
- Local Kubernetes (Minikube) with KEDA autoscaling.
- Single-tenant (P3).

### 1.4 v1 task types (P2)

| Type | Runtime | Purpose |
|---|---|---|
| `email.send` | Go | Send an email through SMTP to Mailpit |
| `report.pdf` | Go | Generate a PDF report and store it in SeaweedFS |
| `chaos.run` | Go | Configurable test task: sleep, fail N times, fail permanently, panic, exceed timeout, ignore cancellation |
| `csv.process` | Python | Read a CSV from SeaweedFS, validate/aggregate it, store a result file |
| `image.resize` | Python | Resize an image from SeaweedFS (Pillow), store the output |

### 1.5 Hard constraints

- **100% free**: every tool, library, image and service must be open source or free of charge. No paid SaaS, no paid tiers, no trials.
- **Local-first**: v1 runs entirely on the owner's machine (docker compose and Minikube).
- **English** for code, comments, commits, docs and UI text (P5).

---

## 2. Constitution (non-negotiable principles)

1. **Spec first.** No code without an approved spec. Specs are Markdown, live in the repo, and are the contract.
2. **Modular monolith + hexagonal.** One codebase, six modules, each with `domain → app → ports → adapters`. The domain never imports infrastructure (Gin, pgx, Redis, Asynq, gRPC, Hydra SDK). Enforced in CI (P8).
3. **PostgreSQL is the source of truth.** Redis is transport only. Every state change is persisted in PostgreSQL first (transactional outbox) (P9).
4. **At-least-once delivery.** Handlers must be idempotent; clients may send `Idempotency-Key` (P10).
5. **Test-first.** Every acceptance criterion has at least one automated test that references it. CI must be green to merge.
6. **Everything is free and open source.**
7. **Contracts are generated, never hand-synced.** `api/openapi.yaml` and `proto/*.proto` are the source; servers and clients are generated.
8. **Observability is a feature.** Every new component exposes metrics, structured logs and traces.
9. **Small, reversible steps.** Short branches, small PRs, Conventional Commits.
10. **No AI attribution** in commits, PRs or generated files.
11. **No invented decisions.** Anything not covered here is escalated to the owner and recorded as an ADR.

---

## 3. Technology stack

| Area | Choice | Notes |
|---|---|---|
| Main language | **Go 1.27** | API, scheduler, Go workers, Worker Gateway, CLI |
| REST framework | **Gin 1.12** | Handlers generated by oapi-codegen (gin server, strict mode) |
| Specialized workers | **Python 3.14 + uv** | grpcio, pydantic, Pillow; ruff + mypy + pytest |
| Queue library | **Asynq** (latest v0.x at bootstrap) | Weighted queues, retries, delays, timeouts, cancellation, archive (DLQ) |
| Broker | **Redis 8** (open-source edition) | Asynq compatibility proven by an integration test |
| Database | **PostgreSQL 18** | Aion DB + separate `hydra` database on the same instance |
| DB access | **sqlc + pgx v5** | |
| Migrations | **goose** | Run via `aion migrate up` |
| Internal RPC | **gRPC + Protocol Buffers**, managed with **buf** | Only between Worker Gateway and Python workers |
| Identity / OAuth2 | **Ory Hydra v2** | JWT access-token strategy; own login/consent UI |
| Password hashing | **argon2id** | |
| Object storage | **SeaweedFS** (S3 API) | MinIO excluded (no longer publishes community images) |
| Local email | **Mailpit** | |
| Frontend | **React + TypeScript, Vite SPA, pnpm** | Tailwind + shadcn/ui, TanStack Query, TanStack Router, Recharts |
| Frontend serving | **nginx** container | Static files + reverse proxy |
| Logs | **slog** (JSON) → **Grafana Alloy** → **Loki** | |
| Metrics | **Prometheus** + **Grafana** | |
| Tracing | **OpenTelemetry** → **Jaeger** | |
| Containers | **Docker Engine** + docker compose | |
| Kubernetes | **Minikube**, manifests with **Kustomize** | Helm chart later |
| Cluster entry | **Gateway API + Envoy Gateway** | ingress-nginx is retired (March 2026) |
| Autoscaling | **KEDA** (Redis list scaler on queue depth) | |
| Secrets in K8s | **Sealed Secrets** | Encrypted secrets can live in the public repo |
| CI | **GitHub Actions** (public repo) + **GHCR** | Trivy image scanning |
| Releases | **SemVer + release-please** | Driven by Conventional Commits |
| Dependency updates | **Renovate** | |
| Testing | Go `testing` + testify + testcontainers-go; pytest; Vitest + Testing Library; Playwright; Schemathesis; k6 | |
| Linting | golangci-lint, go-arch-lint (or depguard), ruff, mypy, eslint + prettier, buf lint | |
| Dev tooling | Makefile, `air` (hot reload) | |
| License | **MIT**, public GitHub repo | |

Versions marked "latest" are pinned to the exact version when first added (see §0 rule 4).

---

## 4. Functional requirements

IDs are stable. Feature specs and tests reference them.

### 4.1 Task submission and querying (`tasks` module)

- **FR-001** A client can submit a task with `type`, `payload`, optional `priority` (`critical|high|default|low`), optional `process_at`, optional `timeout_seconds`, optional `max_retries` and optional `Idempotency-Key` header.
- **FR-002** The payload is validated against the JSON Schema registered for the task type; invalid payloads are rejected with `422` before anything is persisted.
- **FR-003** Unknown task types are rejected with `422`.
- **FR-004** A submission with an `Idempotency-Key` already used by the same client within 24 h returns the original task (`200`) instead of creating a new one. Same key with a different body returns `409`.
- **FR-005** Submission persists the task (`pending`) and an outbox event in one transaction and returns `202` with the task ID.
- **FR-006** A client can get a task by ID, including status, attempts, result and timestamps.
- **FR-007** A client can list tasks with filters (status, type, priority, created range) and cursor pagination.
- **FR-008** A client can list all execution attempts of a task (attempt number, worker, start/end, outcome, error).
- **FR-009** A task result is stored as JSON (≤ 64 KiB) and/or as references to objects in SeaweedFS.

### 4.2 Task registry

- **FR-010** Every task type is declared in a registry with: name, runtime (`go|python`), JSON Schema, default priority, default timeout, max timeout, default max retries.
- **FR-011** `GET /api/v1/task-types` lists registered types and their schemas.

### 4.3 Scheduling (`scheduling` module)

- **FR-012** A task with `process_at` in the future is stored as `scheduled` and becomes `queued` at that time.
- **FR-013** Admins can create, update, pause, resume and delete cron schedules (cron expression, timezone, task type, payload, priority).
- **FR-014** On each cron tick the scheduler creates a regular task through the `tasks` application service (same validation and outbox path).
- **FR-015** Only one scheduler instance fires cron ticks at a time (leader election via PostgreSQL advisory lock).

### 4.4 Execution (`execution` module)

- **FR-016** An outbox relay publishes pending outbox events to the broker and marks them published; it is safe to run concurrently (`FOR UPDATE SKIP LOCKED`).
- **FR-017** Go workers process Go-runtime tasks from Asynq using weighted priority queues.
- **FR-018** Python workers process Python-runtime tasks through the Worker Gateway over gRPC streaming.
- **FR-019** Every attempt is recorded (start, end, worker ID, outcome, error message, duration).
- **FR-020** A retryable failure schedules a new attempt using exponential backoff with full jitter until `max_retries` is reached.
- **FR-021** A permanent failure (handler signals non-retryable) moves the task to `failed` without further retries.
- **FR-022** A task that exhausts its retries moves to `dead` (Dead Letter Queue).
- **FR-023** Each attempt is limited by the task timeout; exceeding it counts as a retryable failure.
- **FR-024** Admins can retry or discard tasks in the DLQ (`failed` and `dead`), individually or in bulk.

### 4.5 Cancellation

- **FR-025** A client can cancel a task in `pending`, `scheduled`, `queued` or `retrying`; it is removed from the broker and becomes `cancelled`.
- **FR-026** A client can cancel a `running` task; the worker receives a cooperative cancellation signal (Go `context`, gRPC `Cancel` message for Python). When the handler stops, the task becomes `cancelled`.
- **FR-027** Cancelling a task in a terminal state returns `409`.

### 4.6 Workers and queues (`execution` + `platform`)

- **FR-028** Every worker registers on start and sends a heartbeat every 10 s.
- **FR-029** A worker that misses 3 consecutive heartbeats (30 s) is marked `lost`; its running tasks are returned to the queue (Go tasks via Asynq lease expiry, Python tasks via the Gateway).
- **FR-030** On SIGTERM a worker stops taking new tasks, lets running tasks finish within a 30 s grace period, then returns unfinished tasks to the queue **without consuming a retry**, deregisters and exits.
- **FR-031** Admins can pause and resume a queue.
- **FR-032** The platform exposes queue stats (depth per state, throughput, latency) and worker list (status, last heartbeat, current load).

### 4.7 Audit and retention (`audit` module)

- **FR-033** Every state transition of a task is appended to an audit log (from, to, actor, reason, timestamp).
- **FR-034** Admin actions (pause queue, retry DLQ, create schedule, manage users/clients) are audited.
- **FR-035** A built-in recurring task deletes executions, audit entries and terminal tasks older than 30 days (configurable).

### 4.8 Identity (`identity` module)

- **FR-036** Machine clients authenticate with OAuth2 client credentials issued by Ory Hydra; scopes: `tasks:read`, `tasks:write`.
- **FR-037** Dashboard users log in with Authorization Code + PKCE through Hydra. Aion provides the **login** and **consent** screens and backend endpoints that accept/reject Hydra challenges.
- **FR-038** Dashboard users are stored in Aion (email, argon2id hash, role `admin|viewer`, active flag).
- **FR-039** Admins can create, deactivate and change the role of users.
- **FR-040** Admins can register, list and revoke OAuth2 machine clients (Aion calls Hydra's Admin API); the client secret is shown once.
- **FR-041** A bootstrap command `aion admin create --email ...` creates the first admin user.

### 4.9 Dashboard

- **FR-042** Screens: Login, Consent, Overview, Task list, Task detail (attempt timeline), Queues, Workers, DLQ, Cron schedules, Users, OAuth2 clients.
- **FR-043** Task list, task detail, queues and workers update in real time through SSE.
- **FR-044** `viewer` users have read-only access; mutating actions require `admin`.

### 4.10 Platform

- **FR-045** Each role exposes `/healthz` (liveness) and `/readyz` (readiness: dependencies reachable).
- **FR-046** Per-client rate limiting with a sliding window in Redis; exceeding it returns `429` with `Retry-After`.

---

## 5. Non-functional requirements

| ID | Category | Requirement | Verified by |
|---|---|---|---|
| NFR-001 | Performance | p95 latency of `POST /api/v1/tasks` < 50 ms at 200 req/s on the reference local machine | k6 |
| NFR-002 | Throughput | Sustained ~200 tasks/s processed end-to-end with `chaos.run` (no-op) tasks | k6 + metrics |
| NFR-003 | Durability | 10,000 submitted tasks reach a terminal state with **zero loss** | k6 + DB assertion |
| NFR-004 | Fault tolerance | Killing a worker, the broker or an API pod mid-run loses no task; affected tasks complete after recovery | chaos tests |
| NFR-005 | Recovery | Tasks of a lost worker are re-queued within 60 s of its last heartbeat | chaos tests |
| NFR-006 | Consistency | No task is published to the broker without a committed DB row (outbox) | integration tests |
| NFR-007 | Security | No endpoint except health, login/consent and Hydra flows is reachable without a valid token; secrets never committed in plain text | tests + gitleaks in CI |
| NFR-008 | Security | Container images have no CRITICAL vulnerabilities (Trivy) | CI |
| NFR-009 | Maintainability | Architecture rules enforced by linter; CI fails on violations | CI |
| NFR-010 | Testability | ≥ 80% coverage on `domain/` and `app/` packages (generated code excluded) | CI |
| NFR-011 | Observability | Every task can be followed end-to-end with one trace ID (API → outbox → broker → worker) | Jaeger + E2E test |
| NFR-012 | Operability | Graceful shutdown completes within 30 s; no task is lost on rolling update | chaos tests |
| NFR-013 | Scalability | Worker Deployments scale on queue depth (KEDA), including to zero | K8s test |
| NFR-014 | Cost | All components are free and open source | review |
| NFR-015 | Portability | `make dev` starts the full local stack on Linux, macOS and Windows (WSL2) | manual + CI |
| NFR-016 | Accessibility | Dashboard meets WCAG 2.1 AA for contrast and keyboard navigation | Playwright + axe |

---

## 6. Domain model

### 6.1 Entities

- **Task** — `id (UUIDv7)`, `type`, `payload`, `priority`, `status`, `process_at`, `timeout`, `max_retries`, `attempt_count`, `result`, `result_refs`, `last_error`, `idempotency_key`, `client_id`, `trace_id`, timestamps.
- **Execution (attempt)** — `id`, `task_id`, `attempt_number`, `worker_id`, `started_at`, `finished_at`, `outcome (succeeded|retryable_error|permanent_error|timeout|cancelled|lost|requeued)`, `error`.
- **TaskType** — registry entry (see FR-010). Defined in code, not in the DB.
- **Worker** — `id`, `runtime (go|python)`, `hostname`, `queues`, `concurrency`, `status (active|draining|lost|stopped)`, `last_heartbeat_at`, `running_count`.
- **CronSchedule** — `id`, `name`, `cron_expr`, `timezone`, `task_type`, `payload`, `priority`, `paused`, `last_fired_at`, `next_fire_at`.
- **OutboxEvent** — `id`, `task_id`, `kind (enqueue|cancel)`, `created_at`, `published_at`.
- **AuditEntry** — `id`, `entity`, `entity_id`, `action`, `from_state`, `to_state`, `actor`, `reason`, `at`.
- **User** — `id`, `email`, `password_hash`, `role`, `active`, timestamps.
- **OAuth2 client** — owned by Hydra; Aion keeps only a reference (`client_id`, `name`, `created_by`, `revoked_at`).

### 6.2 Task state machine (9 states)

```mermaid
stateDiagram-v2
    [*] --> pending: submitted (row + outbox)
    pending --> queued: relay publishes (immediate)
    pending --> scheduled: relay publishes (process_at in future)
    scheduled --> queued: process_at reached
    queued --> running: worker picks up
    running --> succeeded: handler OK
    running --> retrying: retryable error / timeout, attempts left
    retrying --> queued: backoff elapsed
    running --> failed: permanent error
    running --> dead: retries exhausted
    running --> queued: graceful shutdown / worker lost (no retry consumed)
    failed --> queued: retried from DLQ
    dead --> queued: retried from DLQ
    pending --> cancelled
    scheduled --> cancelled
    queued --> cancelled
    retrying --> cancelled
    running --> cancelled: cooperative cancel acknowledged
    succeeded --> [*]
    cancelled --> [*]
```

- Terminal states: `succeeded`, `cancelled`. `failed` and `dead` are terminal unless retried from the DLQ.
- Transitions are implemented **only** in `internal/tasks/domain` and covered by table-driven tests of every valid and invalid transition.
- Asynq states are mapped to domain states in an adapter; the domain never depends on Asynq.

---

## 7. Architecture

### 7.1 System view

```mermaid
flowchart LR
    Client[Client apps] -->|OAuth2 client credentials| Hydra[Ory Hydra]
    Client -->|REST + JWT| GW[Envoy Gateway]
    Browser[Dashboard user] --> GW
    GW --> Web[nginx + React SPA]
    GW --> API[aion api]
    GW --> Hydra
    API --> PG[(PostgreSQL 18)]
    API --> Redis[(Redis 8)]
    Sched[aion scheduler<br/>outbox relay + cron] --> PG
    Sched --> Redis
    GoW[aion worker<br/>Go handlers] --> Redis
    GoW --> PG
    GoW --> S3[(SeaweedFS)]
    GoW --> Mail[Mailpit]
    WG[aion gateway<br/>Worker Gateway] --> Redis
    WG --> PG
    PyW[Python workers] <-->|gRPC stream| WG
    PyW --> S3
    Hydra --> PG
```

### 7.2 Single binary, multiple roles (P6)

One Go binary `aion`, one container image, subcommands:

| Command | Role | Contents |
|---|---|---|
| `aion api` | HTTP API | REST (Gin), SSE hub, rate limiting, Hydra login/consent backend |
| `aion scheduler` | Background coordinator | Outbox relay, cron (leader-elected), delayed-task bookkeeping, retention job trigger, lost-worker detector |
| `aion worker` | Go worker | Asynq server for `go.*` queues |
| `aion gateway` | Worker Gateway | Asynq server for `py.*` queues + gRPC server for Python workers |
| `aion migrate up\|down\|status` | Migrations | goose |
| `aion admin create` | Bootstrap | First admin user |

Each role is a separate Kubernetes Deployment and scales independently. Python workers are a separate image (`workers/python`).

### 7.3 Modules (P7)

| Module | Responsibility | Key ports (interfaces) |
|---|---|---|
| `tasks` | Task aggregate, state machine, registry, submission, query, cancellation, idempotency | `TaskRepository`, `OutboxWriter`, `TaskTypeRegistry`, `Clock`, `IDGenerator` |
| `scheduling` | Delayed tasks, cron schedules, leader election | `ScheduleRepository`, `LeaderLock`, `TaskSubmitter` (consumes `tasks` public API) |
| `execution` | Outbox relay, dispatch, handlers, retries, timeouts, DLQ, workers, heartbeats, Worker Gateway | `Broker` (enqueue/cancel/inspect), `OutboxReader`, `ExecutionRepository`, `WorkerRegistry`, `ObjectStorage`, `Mailer`, `Handler` |
| `audit` | Append-only audit log, retention | `AuditRepository` |
| `identity` | Users, roles, OAuth2 clients, login/consent, token verification | `UserRepository`, `PasswordHasher`, `OAuthProvider` (Hydra admin), `TokenVerifier` (JWKS) |
| `platform` | Health, readiness, queue/worker stats, events for SSE, rate limiting | `HealthChecker`, `EventPublisher`, `EventSubscriber`, `RateLimiter` |

### 7.4 Hexagonal layout per module

```
internal/<module>/
├── domain/        # entities, value objects, domain errors, state machine — pure Go, no external imports
├── app/           # use cases (commands/queries), transaction boundaries; depends on domain + ports
├── ports/         # interfaces the app needs (driven) and exposes (driving)
├── adapters/
│   ├── http/      # Gin handlers (generated interface implementations)
│   ├── postgres/  # sqlc queries + repository implementations
│   ├── redis/     # Asynq / pub-sub / rate-limit implementations
│   ├── grpc/      # Worker Gateway server (execution only)
│   └── hydra/     # Hydra admin client (identity only)
└── module.go      # public API of the module + wiring
```

Rules (enforced by go-arch-lint/depguard in CI):

1. `domain` imports only the Go standard library and `internal/shared/kernel` (IDs, time, errors).
2. `app` imports `domain` and `ports` of the same module, plus the **public API** (`module.go`) of other modules.
3. No module imports another module's `domain`, `app`, `ports` or `adapters`.
4. Only `adapters` import infrastructure libraries (gin, pgx, asynq, redis, grpc, otel exporters, hydra client).
5. Wiring happens in `cmd/aion` (composition root) per role.

### 7.5 Shared code

`internal/shared/` contains only cross-cutting, infrastructure-free helpers (`kernel` for IDs/errors/clock) and infrastructure bootstrapping (`config`, `observability`, `database`, `httpserver`) used by the composition root — never by domains.

### 7.6 Queue naming

Asynq consumes by **queue**, not by type, so runtimes need separate queues. The 4 priority levels (P13) exist per runtime:

| Runtime | Queues (weights) |
|---|---|
| Go (`aion worker`) | `go.critical` 8 · `go.high` 4 · `go.default` 2 · `go.low` 1 |
| Python (`aion gateway`) | `py.critical` 8 · `py.high` 4 · `py.default` 2 · `py.low` 1 |

The queue is derived from `registry[type].runtime` + `priority`. Clients only ever see `priority`.

### 7.7 Real-time events

Workers and the API publish domain events (`task.status_changed`, `worker.heartbeat`, `queue.stats`) to the Redis pub/sub channel `aion:events`. Each API instance subscribes and fans out to SSE clients. Events are notifications only; the dashboard re-fetches details through REST.

---

## 8. Key flows

### 8.1 Submission

1. `POST /api/v1/tasks` → auth (JWT, scope `tasks:write`) → rate limit → validate type + JSON Schema.
2. Idempotency check (`client_id`, key, body hash).
3. One DB transaction: insert `tasks` (`pending`), insert `outbox_events` (`enqueue`), insert audit entry.
4. Respond `202 {id, status}`. Trace ID stored in the task.

### 8.2 Dispatch

1. Scheduler's outbox relay selects unpublished events with `FOR UPDATE SKIP LOCKED` (batch 100, poll 200 ms; also wakes on `LISTEN aion_outbox`).
2. Enqueues into Asynq with **Asynq task ID = Aion task ID**, queue per §7.6, `Timeout`, `MaxRetry`, `ProcessAt` if delayed, trace context in the payload envelope.
3. Marks event published; task → `queued` or `scheduled`.
4. If enqueue returns "task ID conflict", the event is considered already published (idempotent relay).

### 8.3 Go execution

1. `aion worker` Asynq server picks the task (weighted). Middleware: extract trace, mark task `running`, insert execution row, publish event.
2. Handler runs with a `context` bounded by the timeout.
3. Outcome mapped by middleware: success → `succeeded`; error → `retrying`; `SkipRetry` → `failed`; last retry → `dead`; context cancelled by user → `cancelled`.
4. Retry delay function: `min(cap, base * 2^attempt)` with full jitter (base 2 s, cap 10 min).

### 8.4 Python execution (Worker Gateway)

1. Python worker opens `WorkerService.Connect` bidirectional stream, sends `Register{runtime, task_types, concurrency}`.
2. `aion gateway` runs an Asynq server on `py.*` queues. Its Asynq handler for each task picks an idle connected Python worker with capacity, sends `Assignment`, and **blocks** until `Result`, timeout, cancellation or worker loss.
3. Python worker sends `Heartbeat` every 10 s and `Progress` (optional), then `Result{success | retryable_error | permanent_error}`.
4. The gateway returns the corresponding outcome to Asynq, so retries/DLQ behave exactly as for Go tasks.
5. If no Python worker is connected, the handler returns a `NoWorkerAvailable` error that is retried after a short delay **without counting toward `max_retries`** (Asynq server `IsFailure` predicate returns `false` for it). The exact mechanism is confirmed in spec 036.

### 8.5 Cancellation

- Not running: `tasks` app writes `cancelled` + outbox `cancel` event → relay deletes it from Asynq (Inspector `DeleteTask`).
- Running: the relay publishes the task id on the Redis channel `aion:cancel` (not Asynq's `CancelProcessing`, which makes Asynq deliver the job again; ADR-0112) and the worker that runs it cancels the handler context. The gateway forwards `Cancel{task_id}` to the Python worker, which must stop cooperatively. Task → `cancelled` when the handler returns.

### 8.6 Worker failure

- Go: Asynq's lease mechanism returns tasks of a dead worker to the queue; Aion records the execution as `lost` and the task goes back to `queued` (no retry consumed).
- Python: missing 3 heartbeats (30 s) or a broken stream → gateway fails the in-flight Asynq handler with a `WorkerLost` error that is not counted as a failure (`IsFailure` → `false`), so the task is requeued without consuming a retry.
- The scheduler's lost-worker detector marks `workers.status = lost` after 30 s without heartbeat.

### 8.7 Graceful shutdown

On SIGTERM: stop fetching → wait up to 30 s (`terminationGracePeriodSeconds: 30`, Asynq `ShutdownTimeout: 25s`) → requeue unfinished tasks without consuming a retry → deregister worker → exit. Python workers implement the same contract (stop accepting assignments, drain, send `Draining`/`Bye`).

### 8.8 Authentication

- **Machine client:** `POST hydra/oauth2/token` (client credentials) → JWT → `Authorization: Bearer`. Aion verifies signature with Hydra's JWKS (cached), `iss`, `aud`, `exp`, scopes.
- **Dashboard user:** SPA (public client, PKCE) → Hydra authorize → redirect to `/auth/login?login_challenge=…` (React) → SPA posts credentials to `POST /api/v1/auth/login` → `identity` verifies argon2id and calls Hydra Admin `accept login` → Hydra redirects to `/auth/consent?consent_challenge=…` → first-party client consent is auto-accepted, injecting `role` into the access-token claims → SPA exchanges code for tokens. Tokens are kept **in memory only**; renewal through Hydra's remembered login session.
- Hydra is configured with `strategies.access_token: jwt`.

---

## 9. Data model (PostgreSQL)

Database `aion` (Hydra uses database `hydra`). All IDs are `uuid` (v7, generated in Go). Timestamps are `timestamptz` (UTC).

| Table | Key columns | Indexes / notes |
|---|---|---|
| `tasks` | id, type, priority, status, payload jsonb, process_at, timeout_seconds, max_retries, attempt_count, result jsonb, result_refs jsonb, last_error, idempotency_key, client_id, trace_id, created_at, updated_at, finished_at | `(status, created_at)`, `(type, created_at)`, unique `(client_id, idempotency_key)` where key not null |
| `idempotency_keys` | client_id, key, body_hash, task_id, expires_at | PK `(client_id, key)`; expires after 24 h |
| `executions` | id, task_id, attempt_number, worker_id, started_at, finished_at, outcome, error | `(task_id, attempt_number)` |
| `outbox_events` | id, task_id, kind, created_at, published_at | partial index on `published_at IS NULL` |
| `cron_schedules` | id, name unique, cron_expr, timezone, task_type, payload jsonb, priority, paused, last_fired_at, next_fire_at | |
| `workers` | id, runtime, hostname, queues text[], concurrency, status, last_heartbeat_at, running_count, started_at | `(status, last_heartbeat_at)` |
| `audit_log` | id, entity, entity_id, action, from_state, to_state, actor, reason, at | `(entity, entity_id, at)` |
| `users` | id, email unique (citext), password_hash, role, active, created_at, updated_at | |
| `oauth_clients` | client_id PK, name, scopes text[], created_by, created_at, revoked_at | Mirror of Hydra clients for the UI |

Retention (FR-035): a built-in cron schedule `system.retention` runs daily at 03:00 UTC, deleting rows older than `AION_RETENTION_DAYS` (default 30) in batches.

---

## 10. REST API

### 10.1 Conventions

- Base path `/api/v1`. JSON only. `snake_case` fields.
- Contract-first: `api/openapi.yaml` (OpenAPI 3.1) → `oapi-codegen` (Gin strict server) → TypeScript client for the dashboard (`openapi-typescript` + `openapi-fetch`).
- Errors: **RFC 9457 Problem Details** (`application/problem+json`) with `type`, `title`, `status`, `detail`, `instance`, plus `errors[]` for validation and `trace_id`.
- Pagination: cursor-based. Request `?limit=50&cursor=…` (max 200). Response `{ "items": [...], "next_cursor": "…" }`. Cursor = opaque base64 of `(created_at, id)`.
- Timestamps RFC 3339 UTC. IDs UUIDv7 strings.
- Every response carries `X-Request-ID` and `traceparent`.

### 10.2 Endpoints

| Method | Path | Scope / role | Description |
|---|---|---|---|
| POST | `/tasks` | `tasks:write` | Submit task (FR-001…005) |
| GET | `/tasks` | `tasks:read` | List with filters |
| GET | `/tasks/{id}` | `tasks:read` | Task detail |
| GET | `/tasks/{id}/executions` | `tasks:read` | Attempts |
| POST | `/tasks/{id}/cancel` | `tasks:write` | Cancel |
| GET | `/task-types` | `tasks:read` | Registry |
| GET | `/dlq` | admin/viewer | Tasks in `failed`/`dead` |
| POST | `/dlq/retry` | admin | Body `{ids: [...]}` or `{filter: {...}}` |
| POST | `/dlq/discard` | admin | Same body |
| GET | `/queues` | admin/viewer | Stats per queue |
| POST | `/queues/{name}/pause` · `/resume` | admin | |
| GET | `/workers` | admin/viewer | Worker list |
| GET/POST | `/schedules` | viewer / admin | List / create |
| GET/PATCH/DELETE | `/schedules/{id}` | viewer / admin | |
| POST | `/schedules/{id}/pause` · `/resume` | admin | |
| GET | `/audit` | admin | Audit log with filters |
| GET/POST | `/users` | admin | |
| PATCH | `/users/{id}` | admin | Role / active |
| GET/POST | `/oauth-clients` | admin | Create returns secret once |
| DELETE | `/oauth-clients/{id}` | admin | Revoke |
| POST | `/auth/login` | public (challenge) | Verify credentials, accept Hydra login |
| GET | `/auth/consent` | public (challenge) | Consent info |
| POST | `/auth/consent` | public (challenge) | Accept/reject consent |
| GET | `/auth/me` | any user | Current user |
| GET | `/events` | any user | **SSE** stream (`text/event-stream`) |
| GET | `/healthz`, `/readyz` | public | Outside `/api/v1` |
| GET | `/metrics` | internal port | Prometheus |

SSE: the SPA uses a fetch-based EventSource client so the `Authorization` header can be sent. Heartbeat comment every 15 s. Events: `task.status_changed`, `worker.updated`, `queue.stats`.

### 10.3 Rate limiting

Sliding window per `client_id` (or user ID) in Redis. Defaults: 50 req/s burst 100 for machine clients; 20 req/s for dashboard users. Configurable. `429` + `Retry-After` + `RateLimit-*` headers.

---

## 11. gRPC contract (Worker Gateway)

`proto/aion/worker/v1/worker.proto` (managed with `buf`; `buf lint` + `buf breaking` in CI). Generated code for Go (`internal/execution/adapters/grpc/gen`) and Python (`workers/python/aion_worker/gen`).

```proto
syntax = "proto3";
package aion.worker.v1;

service WorkerService {
  // Bidirectional stream: one per worker process.
  rpc Connect(stream WorkerMessage) returns (stream GatewayMessage);
}

message WorkerMessage {
  oneof msg {
    Register register = 1;   // first message
    Heartbeat heartbeat = 2; // every 10 s
    Progress progress = 3;
    Result result = 4;
    Draining draining = 5;   // graceful shutdown started
  }
}

message GatewayMessage {
  oneof msg {
    Registered registered = 1;
    Assignment assignment = 2;
    Cancel cancel = 3;
    Shutdown shutdown = 4;
  }
}

message Register   { string worker_id = 1; repeated string task_types = 2; int32 concurrency = 3; string version = 4; }
message Registered { string worker_id = 1; int32 heartbeat_interval_seconds = 2; }
message Heartbeat  { string worker_id = 1; int32 running = 2; }
message Assignment { string task_id = 1; string type = 2; bytes payload_json = 3; int32 attempt = 4; int64 deadline_unix_ms = 5; map<string,string> trace_context = 6; }
message Progress   { string task_id = 1; int32 percent = 2; string message = 3; }
message Result {
  string task_id = 1;
  enum Outcome { OUTCOME_UNSPECIFIED = 0; SUCCESS = 1; RETRYABLE_ERROR = 2; PERMANENT_ERROR = 3; CANCELLED = 4; }
  Outcome outcome = 2;
  bytes result_json = 3;
  repeated string result_refs = 4;
  string error = 5;
}
message Cancel   { string task_id = 1; string reason = 2; }
message Draining { string worker_id = 1; }
message Shutdown { int32 grace_seconds = 1; }
```

Internal-only traffic (cluster network); mTLS is v2 work. Python workers authenticate with a shared token from a Sealed Secret in v1.

---

## 12. Queues and reliability parameters

All configurable through environment variables (prefix `AION_`).

| Parameter | Default | Env var |
|---|---|---|
| Queue weights critical/high/default/low | 8 / 4 / 2 / 1 | `AION_QUEUE_WEIGHTS=8,4,2,1` |
| Go worker concurrency | 10 | `AION_WORKER_CONCURRENCY` |
| Default max retries | 5 | per task type; `AION_DEFAULT_MAX_RETRIES` |
| Backoff | base 2 s, ×2, cap 10 min, full jitter | `AION_RETRY_BASE`, `AION_RETRY_CAP` |
| Default timeout | 5 min (per type, client override ≤ type max) | `AION_DEFAULT_TIMEOUT` |
| Heartbeat interval | 10 s | `AION_HEARTBEAT_INTERVAL` |
| Missed heartbeats before `lost` | 3 (30 s) | `AION_HEARTBEAT_MISSES` |
| Graceful shutdown grace | 30 s (Asynq shutdown 25 s) | `AION_SHUTDOWN_GRACE` |
| Outbox poll / batch | 200 ms / 100 | `AION_OUTBOX_POLL`, `AION_OUTBOX_BATCH` |
| Idempotency key TTL | 24 h | `AION_IDEMPOTENCY_TTL` |
| Payload max size | 256 KiB | `AION_MAX_PAYLOAD` |
| Result JSON max size | 64 KiB | `AION_MAX_RESULT` |
| Retention | 30 days | `AION_RETENTION_DAYS` |
| Rate limit (clients) | 50 req/s, burst 100 | `AION_RATE_LIMIT_CLIENT` |

Large inputs/outputs (images, CSV, PDF) are stored in SeaweedFS; payloads and results carry object keys (`s3://aion-files/<task_id>/<name>`).

---

## 13. Security

- **AuthN:** Ory Hydra (OAuth2 client credentials for machines; Authorization Code + PKCE for the SPA). JWT access tokens verified locally via JWKS.
- **AuthZ:** scopes for machine clients (`tasks:read`, `tasks:write`); roles for users (`admin`, `viewer`) carried as a token claim; checked in HTTP adapters, enforced again in app services for admin use cases.
- **Passwords:** argon2id (memory 64 MiB, iterations 3, parallelism 2 — tunable), constant-time comparison, generic error messages, login rate limit 5/min per IP+email.
- **Login/consent UI:** CSRF protection on login/consent POSTs (Hydra challenge + SameSite cookies), no tokens in URLs or `localStorage`.
- **CORS:** only the dashboard origin.
- **Secrets:** 12-factor env vars. Local: `.env` (git-ignored) + versioned `.env.example`. Kubernetes: **Sealed Secrets** committed encrypted. `gitleaks` runs in CI and as a pre-commit hook.
- **Supply chain:** Trivy scans images; Renovate keeps dependencies current; images run as non-root, read-only root filesystem, distroless/minimal bases.
- **Headers:** security headers on nginx (CSP, X-Content-Type-Options, Referrer-Policy, frame-ancestors none).
- **Out of scope v1:** mTLS between services, MFA, password reset by email (documented in §23).

---

## 14. Observability

- **Logs:** `log/slog` JSON to stdout. Mandatory fields: `time`, `level`, `msg`, `service`, `role`, `trace_id`, `span_id`, `task_id` (when applicable), `worker_id`. Python uses `structlog` with the same fields. Collected by Grafana Alloy → Loki.
- **Metrics (Prometheus, `/metrics` on an internal port):**
  - `aion_tasks_submitted_total{type,priority}`
  - `aion_tasks_completed_total{type,outcome}`
  - `aion_task_duration_seconds{type}` (histogram)
  - `aion_task_queue_wait_seconds{queue}` (histogram)
  - `aion_queue_depth{queue,state}`
  - `aion_outbox_lag_seconds`, `aion_outbox_pending`
  - `aion_workers{runtime,status}`
  - `aion_http_request_duration_seconds{route,method,status}`
  - `aion_rate_limited_total{client}`
  - Go runtime and process metrics.
- **Traces:** OpenTelemetry SDK (Go and Python) → OTLP → Jaeger. Trace context is stored in the task and propagated through the outbox, Asynq payload envelope and gRPC `trace_context`, so one trace spans API → relay → worker.
- **Dashboards (Grafana, provisioned as code in `deploy/observability/`):** Overview, Queues, Workers, API, Outbox. **Alerts:** outbox lag > 10 s, DLQ growth, lost workers, p95 API latency > 50 ms.

---

## 15. Testing strategy

| Level | Tools | Scope | When |
|---|---|---|---|
| Unit | Go `testing` + testify; pytest; Vitest + Testing Library | domain, app (with fake ports), React components | every PR |
| Architecture | go-arch-lint / depguard | layering rules | every PR |
| Integration | testcontainers-go (PostgreSQL 18, Redis 8, Hydra, SeaweedFS) | adapters, outbox relay, Asynq compatibility | every PR |
| Contract | Schemathesis against `openapi.yaml`; `buf breaking` | API and proto compatibility | every PR |
| E2E | Playwright (+ axe for accessibility) | dashboard flows incl. login/consent | PRs touching `web/` + nightly |
| Load | k6 | NFR-001…003 | nightly / on demand |
| Chaos | scripted (kill pods/containers, restart Redis) + assertions on DB | NFR-004, 005, 012 | nightly / on demand |

- **Coverage gate:** ≥ 80% on `internal/*/domain` and `internal/*/app` (P40). Generated code excluded. Python worker core ≥ 80%.
- **Traceability:** every acceptance criterion has an ID `AC-<spec>-<n>` (e.g., `AC-014-02`). Tests reference it in their name or a comment (`// AC-014-02`). Each `spec.md` contains a table AC → test(s).
- **Test data:** builders/factories per module; no shared mutable fixtures.
- **Determinism:** time and IDs injected through `Clock`/`IDGenerator` ports; Go 1.27 `testing/synctest` for concurrency tests.
- **The `chaos.run` task type** is the main tool for reliability tests (fail N times, sleep, panic, exceed timeout, ignore cancel).

---

## 16. Repository layout

```
aion-grid/
├── CLAUDE.md
├── README.md
├── LICENSE                         # MIT
├── Makefile
├── go.mod                          # module github.com/<github-user>/aion-grid
├── .env.example
├── .claude/settings.json
├── .githooks/commit-msg
├── .github/
│   ├── workflows/                  # ci.yml, nightly.yml, release.yml
│   └── renovate.json
├── api/openapi.yaml
├── proto/aion/worker/v1/worker.proto
├── buf.yaml, buf.gen.yaml
├── cmd/aion/                       # main + role subcommands (composition root)
├── internal/
│   ├── tasks/{domain,app,ports,adapters}/
│   ├── scheduling/...
│   ├── execution/...
│   ├── audit/...
│   ├── identity/...
│   ├── platform/...
│   └── shared/{kernel,config,observability,database,httpserver}/
├── db/
│   ├── migrations/                 # goose
│   └── queries/                    # sqlc
├── sqlc.yaml
├── workers/python/                 # uv project: aion_worker/ (sdk, handlers), tests/
├── web/                            # Vite + React + TS (pnpm)
├── deploy/
│   ├── compose/                    # docker-compose.yml (+ observability profile)
│   ├── docker/                     # Dockerfiles (aion, python-worker, web)
│   ├── k8s/base/, k8s/overlays/minikube/
│   ├── hydra/                      # Hydra config
│   └── observability/              # Grafana dashboards, Prometheus rules, Alloy config
├── tests/
│   ├── e2e/                        # Playwright
│   ├── load/                       # k6
│   └── chaos/
├── specs/
│   ├── _templates/
│   └── NNN-<feature>/{spec.md,plan.md,tasks.md}
└── docs/
    ├── constitution.md, SPEC.md, ARCHITECTURE.md, TESTING.md, CONTRIBUTING.md, ROADMAP.md
    ├── AION-GRID-DESIGN.md
    └── adr/
```

---

## 17. Local development

- `make dev` → `docker compose up` for dependencies + `air` for `aion api|scheduler|worker|gateway` + `pnpm dev` for the dashboard + `uv run` for a Python worker.
- `make dev-obs` → also starts Prometheus, Grafana, Loki, Alloy, Jaeger (compose profile `observability`).
- Other targets: `make generate` (sqlc, oapi-codegen, buf, TS client), `make migrate`, `make lint`, `make test`, `make test-integration`, `make e2e`, `make load`, `make chaos`, `make images`, `make k8s-up`, `make k8s-deploy`, `make seed`.

| Service | Local port |
|---|---|
| Aion API | 8080 (metrics 9100) |
| Worker Gateway gRPC | 50051 |
| Dashboard (Vite dev) | 5173 |
| PostgreSQL | 5432 |
| Redis | 6379 |
| Hydra public / admin | 4444 / 4445 |
| SeaweedFS S3 | 8333 |
| Mailpit UI / SMTP | 8025 / 1025 |
| Grafana | 3000 |
| Prometheus | 9090 |
| Loki | 3100 |
| Jaeger UI | 16686 |

---

## 18. Kubernetes deployment

- **Cluster:** Minikube. Manifests in `deploy/k8s` with Kustomize (`base` + `overlays/minikube`).
- **Namespaces:** `aion` (app), `aion-data` (PostgreSQL, Redis, SeaweedFS, Hydra, Mailpit), `observability`, `keda`, `envoy-gateway-system`, `kube-system` (Sealed Secrets controller).
- **Workloads:** Deployments `aion-api` (2 replicas), `aion-scheduler` (2 replicas, leader-elected), `aion-worker` (KEDA), `aion-gateway` (1–2), `python-worker` (KEDA), `aion-web`; StatefulSets for PostgreSQL, Redis, SeaweedFS; Job `aion-migrate` (runs before API rollout).
- **Probes:** liveness `/healthz`, readiness `/readyz`; workers use an HTTP health port.
- **Shutdown:** `terminationGracePeriodSeconds: 30`, `preStop` sleep 5 s on API pods.
- **Autoscaling:** KEDA `ScaledObject` with the Redis list scaler on Asynq pending lists (`go.*` → `aion-worker`, `py.*` → `python-worker`), min 0, max 10. API uses HPA on CPU.
- **Entry:** Gateway API resources (`Gateway`, `HTTPRoute`) served by Envoy Gateway: `/` → web, `/api` → api, `/oauth2`, `/.well-known` → Hydra public. Local hostname `aion.local`.
- **Secrets:** Sealed Secrets; the controller key is backed up outside the repo.
- **Security context:** non-root, read-only FS, dropped capabilities, resource requests/limits on every container, NetworkPolicies between namespaces.
- **Helm chart:** later phase (v1.x), generated from the Kustomize base.

---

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

---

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

---

## 21. Architecture Decision Records (index)

Each row becomes `docs/adr/NNNN-<slug>.md` using the template in §20.6 (context = rationale column, alternatives = the options that were rejected).

| ADR | Decision | Rationale (short) | Rejected alternatives |
|---|---|---|---|
| 0001 | Portfolio/learning goal | Optimizes for demonstrable practices | Production product |
| 0002 | v1 task types: real + `chaos` | Realistic and testable faults | Demo-only, real-only |
| 0003 | Single-tenant, per-client OAuth2 credentials | Simplicity | Multi-tenant |
| 0004 | Local SLOs (10k tasks, p95 < 50 ms, ~200/s) | Measurable on a laptop | Ambitious targets, none |
| 0005 | English everywhere | Industry standard, portfolio reach | Spanish docs |
| 0006 | Modular monolith | Simple to build, can be split later | Microservices, classic monolith |
| 0007 | Hexagonal architecture per module | Testable, infrastructure-agnostic domain | Clean Architecture, layered |
| 0008 | Single binary with role subcommands | One image, independent scaling | Several binaries, single process |
| 0009 | Six modules | Clear bounded contexts | 4 modules, defer |
| 0010 | Architecture rules enforced in CI | Humans and AI make mistakes | Conventions only, manual review |
| 0011 | PostgreSQL source of truth + transactional outbox | No lost or phantom tasks | Redis as truth, dual write |
| 0012 | At-least-once + idempotency | Realistic guarantee | At-most-once, exactly-once |
| 0013 | Asynq on Redis for Go workers | Mature feature set, MIT | River, custom Streams, NATS |
| 0014 | Python via Go Worker Gateway (gRPC streaming) | Asynq is Go-only; gives gRPC a real use | Separate Streams queue, no Python |
| 0015 | Worker liveness by periodic heartbeat; 3 misses | Simple, reliable | Active health checks, combined |
| 0016 | Graceful shutdown, 30 s grace, requeue without retry | Safe rolling updates | Immediate shutdown |
| 0017 | 4 priority queues per runtime, weighted 8/4/2/1 | No starvation, clear priorities | Single queue, strict priority, aging |
| 0018 | Exponential backoff + full jitter, 5 retries | Avoids thundering herd | Fixed interval, none |
| 0019 | Actionable DLQ | Operability | Read-only DLQ, no DLQ |
| 0020 | Cancellation of pending and running (cooperative) | Complete feature without corrupting state | Pending only, forced kill |
| 0021 | Cron schedules stored in DB, leader-elected scheduler | Editable at runtime, no double firing | Static YAML, none |
| 0022 | 5 min default timeout, per type | Frees stuck workers | 30 min, none |
| 0023 | SeaweedFS for files | Free S3 API; MinIO stopped publishing images | Garage, local volume |
| 0024 | No workflows/DAGs in v1 | Focus | Chains, DAG |
| 0025 | REST: `/api/v1`, RFC 9457, cursor pagination | Standards, stable paging | Custom errors, offset |
| 0026 | Contract-first OpenAPI + oapi-codegen | No drift; generated TS client | Code-first, none |
| 0027 | Ory Hydra for OAuth2/OIDC with own login/consent UI | Standards-based auth, learning value | API keys, Keycloak, Kratos |
| 0028 | Users managed by `identity` module (argon2id) | Full control, learning | Ory Kratos, static users |
| 0029 | Login/consent screens inside the React SPA | One frontend | Go templates, separate SPA |
| 0030 | Rate limiting per client in Redis | Fairness | Per IP, none |
| 0031 | SSE for real-time | Simple, one-way is enough | WebSocket, polling |
| 0032 | sqlc + pgx | Explicit SQL, typed code | GORM, ent |
| 0033 | goose migrations | Simple, embeddable | golang-migrate, Atlas |
| 0034 | UUIDv7 IDs | Time-ordered, index-friendly | UUIDv4, bigserial |
| 0035 | PostgreSQL 18 | Stable; 19 is very recent | 19, 17 |
| 0036 | Redis 8 | Free OSS edition, market standard | Valkey, 7.4 |
| 0037 | 30-day retention via own cron | Bounded storage, dogfooding | 90 days, forever |
| 0038 | Vite SPA + pnpm | No Node server needed | Next.js, npm |
| 0039 | Tailwind + shadcn/ui + TanStack + Recharts | Modern, owned components | MUI, Ant Design |
| 0040 | Dashboard v1 screens (full set) | Covers all operations | Reduced set |
| 0041 | Dashboard in separate nginx container | DevOps practice | go:embed |
| 0042 | slog + Prometheus + Grafana + Loki | Complete free stack | No Loki, logs only |
| 0043 | OpenTelemetry + Jaeger | End-to-end tracing | Tempo, none |
| 0044 | Full testing toolset | Professional QA coverage | Minimal, no E2E |
| 0045 | 80% coverage gate on domain/app | Gate where logic lives | Global gate, none |
| 0046 | k6 load + chaos tests | Proves NFRs | Load only, none |
| 0047 | Monorepo | Single CI, synced contracts | Multiple repos |
| 0048 | compose + air + Makefile | Fast inner loop | Minikube-only, Taskfile |
| 0049 | Minikube | Easy addons, learning | kind |
| 0050 | Kustomize first, Helm later | Readable YAML while learning | Helm first, raw YAML |
| 0051 | KEDA on queue depth | Correct signal for queues | HPA CPU, manual |
| 0052 | Full CI from Phase 0, GHCR, Trivy | Quality from day one | Lint+tests only, Argo CD now |
| 0053 | Local only in v1; optional free-tier cloud in v2 | 100% free constraint | Cloud in v1, never |
| 0054 | Public repo, MIT | Portfolio, free CI | Apache 2.0, private |
| 0055 | Trunk-based + Conventional Commits | Small PRs, automated releases | GitFlow, direct commits |
| 0056 | SDD with two-level Markdown specs, own templates | Focused context for Claude Code, traceability | Spec Kit, single file |
| 0057 | Python 3.14 + uv | Mature ecosystem, fast tooling | 3.15, Poetry |
| 0058 | 9-state task state machine in domain | Precise lifecycle, testable | 5 states, Asynq states |
| 0059 | Task type registry with JSON Schema | Fail fast with 422 | Worker-side validation, none |
| 0060 | Heartbeat every 10 s (lost after 30 s) | Fast detection, low load | 5 s, 30 s |
| 0061 | Shutdown grace 30 s, then requeue | Matches K8s default | 5 min, 10 s |
| 0062 | Env vars + Sealed Secrets | Secrets safely versioned in public repo | Plain K8s Secrets, Vault |
| 0063 | Gateway API + Envoy Gateway | ingress-nginx retired; current standard | Traefik, ingress-nginx |
| 0064 | SemVer + release-please + Renovate | Automated changelog and updates | Dependabot, manual |
| 0065 | 100% free and open-source stack | Owner constraint | — |
| 0066 | No AI attribution in Git | Owner requirement | — |
| 0067 | Go 1.27, Gin 1.12 | Current stable versions | Go 1.26, Gin 1.10 |
| 0068 | Mailpit for local email | Free, no external service | Real SMTP provider |
| 0069 | Runtime-prefixed queues (`go.*`, `py.*`) | Asynq consumes by queue; runtimes must not steal each other's tasks | Shared queues |

---

## 22. Roadmap and feature specs (v1)

Each phase ends with its exit criteria green in CI. Testing is part of every spec, never a separate phase.

### Phase 0 — Foundations
| Spec | Title | Exit criteria |
|---|---|---|
| 001 | Docs bootstrap (split this file, §0) | All target files exist; content identical |
| 002 | Repo skeleton, Go module, Makefile, `.env.example`, LICENSE, README | `make help` works |
| 003 | Git hooks (attribution guard, gitleaks), Claude settings | Hook strips trailers (tested) |
| 004 | CI pipeline skeleton (lint, arch-lint, test, gitleaks) + Renovate + release-please | CI green on empty skeleton |
| 005 | docker compose: PostgreSQL, Redis, Hydra, SeaweedFS, Mailpit | `make dev-deps` healthy |
| 006 | Shared kernel: config, slog logging, clock/ID ports, error model | Unit tests green |

### Phase 1 — Core API and machine auth
| Spec | Title |
|---|---|
| 007 | `aion` CLI with role subcommands, health/readiness endpoints |
| 008 | Migrations (goose) + sqlc setup + initial schema |
| 009 | OpenAPI contract skeleton, oapi-codegen, Problem Details, cursor pagination |
| 010 | Task domain: entity, 9-state machine, domain errors |
| 011 | Task type registry with JSON Schema validation |
| 012 | Submit task (+ outbox write, audit entry, idempotency) |
| 013 | Query tasks (get, list with filters, executions) |
| 014 | Hydra integration: client-credentials JWT verification, scopes |
| 015 | Rate limiting |
| 016 | Dockerfile for `aion` + image build/scan in CI |

### Phase 2 — Queue, dispatch and Go workers
| Spec | Title |
|---|---|
| 017 | Asynq adapter (Broker port), runtime-prefixed weighted queues; Redis 8 compatibility test |
| 018 | Outbox relay in `aion scheduler` |
| 019 | `aion worker` role: execution middleware (status, attempts, events) |
| 020 | SeaweedFS ObjectStorage adapter |
| 021 | Handler `chaos.run` |
| 022 | Handler `email.send` (Mailpit) |
| 023 | Handler `report.pdf` |
| 024 | Delayed tasks (`process_at`, `scheduled` state) |

### Phase 3 — Reliability
| Spec | Title |
|---|---|
| 025 | Retries with exponential backoff + jitter; permanent errors |
| 026 | Timeouts per type |
| 027 | Dead Letter Queue API (list, retry, discard, bulk) |
| 028 | Cancellation (pending and running) |
| 029 | Worker registry, heartbeats, lost-worker detection |
| 030 | Graceful shutdown and requeue without retry |
| 031 | Cron schedules (API + leader election) |
| 032 | Audit log API + retention job |
| 033 | Queue pause/resume + queue/worker stats API |
| 034 | Real-time events (Redis pub/sub + SSE endpoint) |

### Phase 4 — Python workers
| Spec | Title |
|---|---|
| 035 | Proto contract with buf, code generation for Go and Python |
| 036 | `aion gateway` role (Asynq `py.*` handler ↔ gRPC stream) |
| 037 | Python worker SDK (connect, heartbeat, drain, cancel) + Dockerfile |
| 038 | Handler `csv.process` (Python) |
| 039 | Handler `image.resize` (Python) |

### Phase 5 — Identity and dashboard
| Spec | Title |
|---|---|
| 040 | Users (identity module, argon2id, roles) + `aion admin create` |
| 041 | Hydra login & consent backend endpoints |
| 042 | Web skeleton (Vite, pnpm, Tailwind, shadcn/ui, TanStack, generated TS client), nginx image |
| 043 | Login and consent screens (PKCE, in-memory tokens) |
| 044 | Overview screen |
| 045 | Task list + task detail with attempt timeline (SSE) |
| 046 | Queues and Workers screens |
| 047 | DLQ screen |
| 048 | Cron schedules screen |
| 049 | Users and OAuth2 clients admin screens |
| 050 | Playwright E2E + accessibility checks |

### Phase 6 — Observability
| Spec | Title |
|---|---|
| 051 | Prometheus metrics (Go + Python) |
| 052 | OpenTelemetry tracing end-to-end + Jaeger |
| 053 | Loki + Alloy log pipeline |
| 054 | Grafana dashboards and alert rules as code |

### Phase 7 — Kubernetes, scale and resilience
| Spec | Title |
|---|---|
| 055 | Kustomize base + Minikube overlay for data services |
| 056 | Sealed Secrets |
| 057 | App Deployments, migrate Job, probes, security contexts, NetworkPolicies |
| 058 | Gateway API + Envoy Gateway routing |
| 059 | KEDA autoscaling for Go and Python workers |
| 060 | k6 load tests validating NFR-001…003 |
| 061 | Chaos tests validating NFR-004, 005, 012 |
| 062 | v1.0.0 release (release-please), README with architecture and demo |

---

## 23. Out of scope / future work (v2+)

- Workflows: task chains and DAGs.
- Multi-tenancy.
- Helm chart; GitOps with Argo CD.
- Cloud deployment on an always-free tier with Terraform (verify zero cost first).
- mTLS between Worker Gateway and Python workers; service mesh.
- MFA and password reset by email.
- Monthly partitioning of `executions` and `audit_log`.
- Task progress streaming to the dashboard.
- Per-type routing to dedicated worker pools.

---

## Appendix A — `CLAUDE.md`

> Copy this block verbatim to `CLAUDE.md` at the repository root.

````markdown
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
````

---

## Appendix B — AI attribution guard

### B.1 `.claude/settings.json` (project) — also add the same keys to `~/.claude/settings.json`

```json
{
  "attribution": {
    "commit": "",
    "pr": ""
  }
}
```

### B.2 `.githooks/commit-msg`

```sh
#!/bin/sh
# Removes AI attribution trailers from commit messages.
sed -i.bak \
  -e '/[Cc]o-[Aa]uthored-[Bb]y:.*[Cc]laude/d' \
  -e '/[Cc]o-[Aa]uthored-[Bb]y:.*anthropic/d' \
  -e '/Generated with \[Claude Code\]/d' \
  -e '/Claude-Session:/d' \
  "$1" && rm -f "$1.bak"
```

Activate once per clone:

```sh
chmod +x .githooks/commit-msg
git config core.hooksPath .githooks
```

`make setup` runs these commands. Spec 003 includes a test that feeds a message with trailers to the hook and asserts they are removed.

---

## Glossary

| Term | Meaning |
|---|---|
| Task | A unit of work submitted by a client |
| Execution / attempt | One run of a task by a worker |
| Outbox | Table of events written in the same transaction as the task, later published to the broker |
| Relay | Process that publishes outbox events to Asynq |
| DLQ | Dead Letter Queue: tasks in `failed` or `dead` |
| Worker Gateway | `aion gateway` role bridging Asynq and Python workers over gRPC |
| Lease | Asynq's time-bound ownership of a task by a worker |
| Port / adapter | Interface the core needs / its infrastructure implementation |
| AC | Acceptance criterion (`AC-NNN-xx`) |
| SDD | Spec-Driven Development |
