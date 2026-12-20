## 22. Roadmap and feature specs (v1)

Each phase ends with its exit criteria green in CI. Testing is part of every spec, never a separate phase.

### The road to 1.0 (ADR-0140)

| Step | Spec | Title |
|---|---|---|
| 1 | 042 | Web skeleton and nginx image |
| 2 | 043 | Login and consent screens |
| 3 | 045 | Tasks with their attempts in real time, and the queues (the queues come from 046) |
| 4 | 063 | The whole system with one command (Docker Compose) |
| 5 | 051 | Prometheus metrics and one Grafana dashboard |
| 6 | 062 | v1.0.0 release, README with architecture and demo |

After 1.0: 044, 046, 047, 048, 049, 050, 052, 053, 054 and 055 to 061.

### Phase 0 — Foundations
| Spec | Title | Exit criteria |
|---|---|---|
| 001 | Docs bootstrap (split this file, §0) | All target files exist; content identical |
| 002 | Repo skeleton, Go module, Makefile, `.env.example`, LICENSE, README | `make help` works |
| 003 | Git hooks (attribution guard, gitleaks), Claude settings | Hook strips trailers (tested) |
| 004 | CI pipeline skeleton (lint, arch-lint, test, gitleaks) + release-please | CI green on empty skeleton |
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
