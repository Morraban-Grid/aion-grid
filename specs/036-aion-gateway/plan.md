# 036 — Plan

## Modules and layers touched

Everything is in `execution` (it already owns the broker, the runner, the workers and, by the architecture
document, the Worker Gateway), plus a small change in `tasks` for the new ending and the composition root.

- `execution`:
  - domain: `Delivery.WorkerID` (optional), `EndLost`, `ErrWorkerLost`, and the pure rules of the pool: `Slots` and
    the choice of a worker (most free slots, lowest id on a tie).
  - ports: `WorkerSessions` is not needed outside the module: the pool is application code. A port `HandlerSet`
    (`Handler(taskType string) (Handler, bool)`) lets the runner ask for handlers; `ports.Handler` stays.
  - app:
    - `Runner` takes a `HandlerSet`; `NewRunner(map)` stays and wraps the map. A handler error `ErrWorkerLost` ends the
      attempt as `EndLost`; the runner uses `Delivery.WorkerID` for the attempt when it is set; `EndLost` answers
      `VerdictRequeue`.
    - `Gateway` (file `gateway.go`): the pool of sessions. It registers, drains, beats and loses sessions, reserves a
      slot for a type (waits up to 2 s), assigns, cancels, completes and shuts down. It talks to the workers through the
      small interface `Session` (`Send(Command) error`, `Close()`), so it knows nothing about gRPC.
    - `GatewayProcessor` (file `gatewayprocessor.go`): a `Processor` for the Asynq server. It reserves a slot, sets
      `Delivery.WorkerID`, runs the runner, always frees the slot, and answers `VerdictWait` when there is no slot.
      `Drain` stops the reservations, sends `Shutdown` and drains the runner.
    - `remoteHandler`: the `Handler` of each declared type. It sends `Assignment` through the reservation, waits for the
      `Result`, the end of its context (it sends `Cancel`, then waits up to 5 s for the `Result`) or `ErrWorkerLost`.
    - `GatewayPresence`: writes the workers in the registry (`Register`, `Beat`, `SetStatus`) through the existing
      `WorkerRegistry` port, and a monitor that marks as lost the sessions silent for `interval × misses`.
  - adapters: `grpc/server.go` (`WorkerServiceServer.Connect`, the token interceptor, the translation between the
    messages of the contract and the commands of the gateway, keepalive), and the existing `asynq.Server` for the `py.*`
    queues.
  - `module.go`: `NewGateway(...)`, `GatewayServer` and the new names.
- `tasks`: `app/attempts.go` handles `EndLost`: outcome `lost`, `Requeue`, no retry spent (the same transition as
  `EndInterrupted`, other outcome).
- `cmd/aion`: `gateway.go` builds the role (settings, gRPC listener, Asynq server of `py.*`, presence, graceful stop) and
  `main.go` runs it for the role `gateway`; `config` gets the three settings.
- `.go-arch-lint.yml`: no change expected (the gRPC adapter lives in `execution-adapters`, which may import vendors).
- Documentation: README, `docs/ARCHITECTURE.md` §8.4 and §17, `docs/SPEC.md` §12, `.env.example`,
  `deploy/compose/generate-env.sh`, `deploy/compose/run.sh`.

## Domain changes (entities, states, errors)

- `EndLost` (EndingKind) and `ErrWorkerLost` (a `kernel` error of kind unavailable, compared with `errors.Is`).
- `Delivery.WorkerID kernel.ID` (zero when the runner uses its own id).
- No change to the task state machine: an attempt that ends as `lost` makes the transition `Requeue` that exists.
- Pure functions: `ChooseWorker(candidates)` returns the one with the most free slots, then the lowest id.

## Ports (new/changed interfaces)

- `ports.HandlerSet` (new). `Runner` depends on it instead of on a map.
- The gateway uses `ports.WorkerRegistry` (existing) and `ports.Processor` (existing, implemented by
  `GatewayProcessor`).
- `Session` and `Command` (assignment, cancel, shutdown) are types of the app layer of `execution`.

## Application

- `Gateway.Register(ctx, Registration, Session) (*Worker, error)`: validates the registration (UUID, types, concurrency),
  replaces an older session of the same id (its tasks end `lost`, AC-013), writes the row `active`, returns the
  heartbeat interval.
- `Gateway.Reserve(ctx, taskType)`: waits up to 2 s for a worker that declares the type, is `active` and has a free
  slot; returns a `Reservation` or `ErrNoWorker`.
- `Reservation.Assign(ctx, input, deadline, trace)` sends the `Assignment` and returns a call that completes with a
  `Result`, with `ErrWorkerLost` or with the cancel; `Reservation.Release()` frees the slot (also when the attempt never
  started).
- `Gateway.Complete(session, result)`: gives the `Result` to the call of its task; a `Result` for no call is ignored.
- `Gateway.Beat`, `Drain`, `Lose(session)`, `Close(session)`; the monitor calls `Lose` for the silent ones.
- Result mapping: SUCCESS → `Result{JSON, Refs}`; RETRYABLE → an error; PERMANENT → `domain.Permanent(error)`;
  CANCELLED and UNSPECIFIED → an error that says what was received (the runner and `tasks` apply the stored cancel
  request, ADR-0112).
- Graceful stop: `GatewayProcessor.Drain(ctx)` rejects new reservations, sends `Shutdown{grace_seconds}` to every
  session, and waits for the runner; when `ctx` ends the runner interrupts the calls (`requeued`). The role then closes the
  sessions and marks the rows `stopped`.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

- gRPC: `WorkerService/Connect` as in spec 035. The interceptor reads `authorization`, compares `Bearer <token>` with
  `subtle.ConstantTimeCompare`, and answers `UNAUTHENTICATED`; the token is never logged. A first message that is not
  `Register`, or a bad one, answers `INVALID_ARGUMENT` with the field name. A reader goroutine turns each `WorkerMessage`
  into a call of the gateway; a writer sends the commands in order with one `Send` at a time. Server options: keepalive
  (ping every 20 s, 10 s timeout) so that a dead connection is seen, and `MaxRecvMsgSize` 4 MiB (the default).
- Registry: the existing `workers` queries; no new SQL. `Worker.Queues` are the `py.*` queue names of the weights.
- Redis: the keys of Asynq and the channel `aion:cancel` that the existing server listens to. No new key.
- The Asynq server for the gateway is `asynqadapter.NewServer` with `Queues = execution.Queues("python", weights)`,
  `Concurrency = AION_GATEWAY_CONCURRENCY` and the processor above.

## Data changes (migrations)

None. `workers.runtime` already accepts `python` (spec 029); to be checked in the tests.

## API / contract changes (openapi.yaml, proto)

None. `GET /workers` already lists the rows with `runtime=python`.

## Configuration

| Variable | Default | Meaning |
|---|---|---|
| `AION_GATEWAY_GRPC_ADDR` | `127.0.0.1:50061` | where the gateway listens for gRPC (ADR-0130) |
| `AION_GATEWAY_TOKEN` | none (required) | the token of the Python workers (ADR-0129) |
| `AION_GATEWAY_CONCURRENCY` | `100` | jobs that the gateway may hold at once |

The first two are read by the role `gateway` (like the settings of the mail and the storage for the worker), the third in
`config.Load`. The values used by the role: `AION_HEARTBEAT_INTERVAL`, `AION_HEARTBEAT_MISSES`, `AION_SHUTDOWN_GRACE`,
`AION_QUEUE_WEIGHTS`, `AION_RETRY_BASE`, `AION_RETRY_CAP`.

## Dependencies added (exact versions, license)

None: `google.golang.org/grpc` v1.85.0 (Apache-2.0) and `google.golang.org/protobuf` v1.36.12 are already direct
dependencies since spec 035. `google.golang.org/grpc/keepalive` and `credentials/insecure` are part of grpc.

## Observability (metrics, logs, spans)

Logs only (metrics and traces are phase 6): `gateway worker connected` (worker id, task types, concurrency),
`gateway worker lost` (worker id, reason `stream` or `silent`), `gateway worker draining`, `gateway assignment sent` and
`gateway result received` (task id, worker id, outcome), `gateway job waits` (task id, reason), `gateway worker
refused` (reason, never the token). No log has a payload, a result, an error text of a worker or the token.

## Test strategy (unit / integration / contract / e2e)

- Unit (app): the pool with a fake `Session` and a fake clock/registry: registration rules, choice by free slots,
  capacity, reservation wait and timeout, assign/complete/cancel, loss by silence, replacement of a session, drain,
  shutdown, result mapping (AC-003 to 013, 015). The runner with `EndLost` and `Delivery.WorkerID`.
- Unit (grpc adapter): with `bufconn`, the token (valid, missing, wrong), the first message, the validation errors, the
  messages that reach the gateway and the order of commands (AC-002, 003, 004, 015).
- Unit (tasks): `EndLost` records `lost` and requeues without spending a retry (AC-011).
- Integration (testcontainers, real PostgreSQL and Redis, a Go gRPC test client as the Python worker, in `cmd/aion`):
  the whole path of each criterion that touches the database or the broker: start with and without the token
  (AC-001), register and the row (AC-004), assignment and attempt (AC-005), results and retries (AC-007), timeout
  (AC-008), cancel (AC-009), waiting without worker (AC-010), loss by break and by silence (AC-011), draining and
  heartbeat (AC-012), replacement (AC-013), graceful stop and exit code (AC-014), Go and Python at the same time
  (AC-016), logs without secrets (AC-017).
- Repository tests: the documents and the env files (AC-018).

## Risks and mitigations

- A `Result` and a timeout at the same instant: the call has one outcome (the first one wins, guarded by a mutex) and a
  late `Result` is ignored.
- A reservation that is never released leaks a slot: `GatewayProcessor.Run` frees it with `defer`, and the test counts
  the slots after every path.
- A slow worker that does not read blocks `Send`: the writer of a session has a bounded queue; when it is full the
  session is closed and its tasks end `lost`.
- Python workers that connect before the database is ready: the registry write fails and is logged, the stream stays
  and the next heartbeat registers it again, as the Go worker does (spec 029).
- Tests that wait for 30 s: the silence limit is `interval × misses`, which the tests set to a few hundred
  milliseconds.
