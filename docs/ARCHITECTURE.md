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

Every process publishes small JSON notifications `{type, at, data}` to the Redis pub/sub channel `aion:events` after the change was committed: `task.status_changed` (`task_id`, `from`, `to`), `worker.updated` (`worker_id`, `status`) and `queue.stats` (the fields of an item of `GET /queues`). Task events come from the audit entry of each task transition (a decorator in the composition root, with `database.AfterCommit`), worker events from the worker registry when a status changes, and the scheduler publishes `queue.stats` every `AION_EVENTS_QUEUE_POLL` for the queues that changed. Publishing is best-effort: a failure is logged and never fails the operation (ADR-0123).

Each API instance has one Redis subscription (the hub) and gives each event to its SSE clients on `GET /events` (scope `events:read`, ADR-0125). A client with a full buffer of 64 events is closed, a silent stream gets a `: heartbeat` comment every `AION_SSE_HEARTBEAT`, at most `AION_SSE_MAX_CLIENTS` streams are open per instance, and nothing is replayed. When the subscription is lost the hub subscribes again with a backoff and sends `stream.reset` so that clients read the state again (ADR-0124). Events are notifications only; the dashboard re-fetches details through REST.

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

The contract is `proto/aion/worker/v1/worker.proto` (spec 035, ADR-0126, ADR-0127): `buf lint` and `buf breaking` in CI, generated Go and Python code committed.

1. Python worker opens `WorkerService.Connect` bidirectional stream, sends `Register{runtime, task_types, concurrency}`.
2. `aion gateway` runs an Asynq server on `py.*` queues. Its Asynq handler for each task picks an idle connected Python worker with capacity, sends `Assignment`, and **blocks** until `Result`, timeout, cancellation or worker loss.
3. Python worker sends `Heartbeat` every 10 s and `Progress` (optional), then `Result{success | retryable_error | permanent_error}`.
4. The gateway returns the corresponding outcome to Asynq, so retries/DLQ behave exactly as for Go tasks.
5. If no connected Python worker declares the task type and has a free slot within 2 s, the job waits: the task stays `queued`, no attempt starts, and the job is delivered again after 10 s without counting toward `max_retries` (ADR-0101, ADR-0128).

Implemented in spec 036 (ADR-0128 to ADR-0130):

- The gateway uses the same `Runner` as the Go worker. Its handlers are "the task types that the connected workers declare"; a job holds one slot of the worker with the most free ones, and the attempt records the id of the Python worker.
- Every call needs the token `AION_GATEWAY_TOKEN` in the metadata `authorization: Bearer <token>`. A worker has one session; a new `Register` with the same `worker_id` replaces the old one.
- The gateway writes the `workers` rows (`runtime = python`): `active` at `Register`, `draining` at `Draining`, `lost` when it is lost, `stopped` when a draining worker leaves.
- The worker side is the package `aion_worker` (spec 037, ADR-0131 to ADR-0133): handlers run in threads and stop cooperatively, the worker reconnects with the same id and its waits grow from 1 s to 30 s, and a stop sends `Draining`, waits for the handlers up to the grace time and exits with code 0.
- `csv.process` (spec 038, ADR-0134) is the first real handler: it checks the payload again, downloads the object to a temporary file, reads it row by row, aggregates in memory only the groups and uploads `result.csv`. The handlers reach SeaweedFS with the `minio` client and the `AION_S3_*` settings (ADR-0135).
- `image.resize` (spec 039, ADR-0136) checks the number of pixels from the header before decoding, applies the EXIF orientation, resizes with Pillow and writes a new file without metadata; both handlers share one store.
- A stop makes `/readyz` answer 503, sends `Shutdown{grace_seconds}`, waits for the jobs in flight and puts back, as `requeued`, the ones that do not finish.

### 8.5 Cancellation

- Not running: `tasks` app writes `cancelled` + outbox `cancel` event → relay deletes it from Asynq (Inspector `DeleteTask`).
- Running: the relay publishes the task id on the Redis channel `aion:cancel` (not Asynq's `CancelProcessing`, which makes Asynq deliver the job again; ADR-0112) and the worker that runs it cancels the handler context. The gateway forwards `Cancel{task_id}` to the Python worker, which must stop cooperatively. Task → `cancelled` when the handler returns.

### 8.6 Worker failure

- Go: Asynq's lease mechanism returns tasks of a dead worker to the queue; Aion records the execution as `lost` and the task goes back to `queued` (no retry consumed).
- Python: missing 3 heartbeats (30 s) or a broken stream → the gateway ends the in-flight attempts with the outcome `lost` (the error `ErrWorkerLost`, which is not counted as a failure), so the task is requeued without consuming a retry (spec 036).
- The scheduler's lost-worker detector marks `workers.status = lost` after 30 s without heartbeat.

### 8.7 Graceful shutdown

On SIGTERM: stop fetching → wait up to 30 s (`terminationGracePeriodSeconds: 30`, Asynq `ShutdownTimeout: 25s`) → requeue unfinished tasks without consuming a retry → deregister worker → exit. Python workers implement the same contract (stop accepting assignments, drain, send `Draining`/`Bye`).

### 8.8 Authentication

- **Machine client:** `POST hydra/oauth2/token` (client credentials) → JWT → `Authorization: Bearer`. Aion verifies signature with Hydra's JWKS (cached), `iss`, `aud`, `exp`, scopes.
- **Dashboard user:** SPA (public client, PKCE) → Hydra authorize → redirect to `/auth/login?login_challenge=…` (React) → SPA posts credentials to `POST /api/v1/auth/login` → `identity` verifies argon2id and calls Hydra Admin `accept login` → Hydra redirects to `/auth/consent?consent_challenge=…` → first-party client consent is auto-accepted, injecting `role` into the access-token claims → SPA exchanges code for tokens. Tokens are kept **in memory only**; renewal through Hydra's remembered login session.
- Hydra is configured with `strategies.access_token: jwt`.

The dashboard users are kept by `identity` (spec 040, ADR-0137): argon2id hashes, the command `aion admin create`, and `/users` for routes that need the role `admin` of a user token instead of a scope. The composition root writes their audit entries, because `audit` imports `identity`.

Login, consent and logout (spec 041, ADR-0138): `identity` answers the challenges through the admin API of Hydra. Hydra remembers a login for 8 hours and the tokens of the dashboard last 15 minutes. The scopes follow the role at consent (a viewer only reads), `role` is a top-level claim, and for a user token the client of the request is the user. `aion admin dashboard-client` registers the public PKCE client. The `/auth` routes need no token, take only JSON and allow no other origin.

The dashboard (spec 042, ADR-0139) is served from one origin: nginx in the image `aion-grid/web`, and Vite in development, forward `/api` to the API and `/oauth2`, `/.well-known` and `/userinfo` to Hydra, whose issuer is the address of the dashboard. The API reads the keys from Hydra itself.

In the browser (spec 043, ADR-0141) the dashboard runs Authorization Code with PKCE, keeps the tokens in memory and renews them one minute before they expire by running the flow in a hidden frame of its own origin. Its screens follow `GET /events` with `fetch` and read again through the REST routes what an event makes old, at most once a second (spec 045, ADR-0142).

### 8.9 Cron ticks

Every scheduler runs the `cron` loop, but only the one that holds the PostgreSQL advisory lock (a session lock on a connection of its own, so it is freed when the connection or the process ends) does anything. Each poll (`AION_CRON_POLL`) the leader takes one due schedule at a time with `for update skip locked`; in one transaction it creates the task through the submission of `tasks` (same checks, outbox and audit; client `cron:<name>`, idempotency key `cron:<schedule id>:<tick>`) and moves `next_fire_at` to the next tick after now. A tick more than a minute late is skipped without making up for it (ADR-0116).

### 8.10 Queue control and stats

The `execution` module serves `GET /queues`, `POST /queues/{name}/pause`, `POST /queues/{name}/resume` and `GET /workers`. The stats come from the Asynq inspector (depth per state, the counters of the day and the latency of the oldest pending task) and the pause is the flag that Asynq keeps in Redis, so every worker of both runtimes obeys it at once; neither is stored in PostgreSQL (ADR-0120, ADR-0121). The workers come from the `workers` table. Every pause and resume writes an audit entry (`entity` `queue`) after the change.

## 14. Observability

The first version has the logs on standard output, the metrics of spec 051 and one dashboard (ADR-0140, ADR-0144); the rest of this section comes after 1.0.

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
│   └── workflows/                  # ci.yml, nightly.yml, release.yml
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

## 17. Local development

- `make up` → the whole system in Docker Compose, with the services of Aion behind the profile `app` (spec 063, ADR-0143).
- `make dev` → `docker compose up` for dependencies + `air` for `aion api|scheduler|worker|gateway` + `pnpm dev` for the dashboard + `uv run` for a Python worker.
- `make dev-obs` → also starts Prometheus, Grafana, Loki, Alloy, Jaeger (compose profile `observability`).
- Other targets: `make generate` (sqlc, oapi-codegen, buf, TS client), `make migrate`, `make lint`, `make test`, `make test-integration`, `make e2e`, `make load`, `make chaos`, `make images`, `make k8s-up`, `make k8s-deploy`, `make seed`.

| Service | Local port |
|---|---|
| Aion API | 8080 (metrics 9100) |
| Worker Gateway gRPC | 50061 locally (`AION_GATEWAY_GRPC_ADDR`; Windows reserves 50000–50059, ADR-0130); 50051 in the cluster |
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
