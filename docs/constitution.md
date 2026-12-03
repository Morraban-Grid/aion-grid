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
