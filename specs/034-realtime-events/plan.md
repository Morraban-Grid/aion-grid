# 034 — Plan

## Modules and layers touched

- `platform` owns the events (section 7.7 of the architecture document):
  - domain: `Event` (`type`, `at`, `data`), the three types and `stream.reset`, `Encode()` to the JSON of AC-034-01.
  - ports: `EventPublisher` (`Publish(ctx, Event) error`) and `EventSubscriber` (`Subscribe(ctx) (Subscription, error)`,
    `Subscription` gives a channel of raw messages and `Close`).
  - app: `Events` (publishes with a 1 s timeout, logs a failure without the content and never returns it to the
    caller: `Publish(ctx, Event)` has no error) and `Hub` (one subscription, many clients).
  - adapters: `redis` (publisher and subscriber on the channel `aion:events`), `http` (the SSE handler).
  - `module.go`: `NewEvents(...)`, `NewHub(...)`, `EventsHandler()`, `Scopes()`.
- `shared/database`: a new `AfterCommit(ctx, fn)`. `InTransaction` of the outermost call keeps a list of functions in
  the context and runs them after `pgx.BeginFunc` commits; on rollback they are dropped. Outside a transaction
  `AfterCommit` runs `fn` at once.
- `identity`: the scope `events:read` (ADR-0125).
- `cmd/aion` (composition root, no domain logic): `events.go` has the three glue pieces that connect the modules:
  1. `eventAudit`, a decorator of `audit.Repository`: after `Append` of an entry with entity `task`, it calls
     `database.AfterCommit` to publish `task.status_changed` with `task_id`, `from`, `to`. Every task transition is
     already audited inside its transaction (seven places in `tasks/app`), so no task code changes.
  2. `eventRegistry`, a decorator of `execution.WorkerRegistry`: it publishes `worker.updated` after `Register`, after
     `SetStatus`, after `MarkLost` (one per worker) and after `Beat` only when the returned previous status differs
     from the new one.
  3. `queuePoller`, a loop of the scheduler role: every `AION_EVENTS_QUEUE_POLL` it calls `Queues.List` (033), keeps
     the last stats of each queue and publishes `queue.stats` for those that changed (all eight the first time).
- `.go-arch-lint.yml`: `platform` adapters may use `redis` (already) and nothing new; `cmd/aion` is free.
- `api/openapi.yaml` and generated code, `api/schemathesis.toml`, README, `docs/ARCHITECTURE.md` §7.7 and §8.

## Domain changes (entities, states, errors)

- `Event{Type, At, Data map[string]any}`; `Encode()` writes `{"type","at","data"}` with `at` in UTC RFC 3339.
- Types: `task.status_changed`, `worker.updated`, `queue.stats`, `stream.reset` (only sent by the hub, never
  published to Redis).
- Constructors `TaskStatusChanged(id, from, to)`, `WorkerUpdated(id, status)`, `QueueStatsChanged(fields)` take only
  identifiers, statuses and numbers, so AC-034-14 holds by construction.

## Ports (new/changed interfaces)

- `platform/ports.EventPublisher`, `platform/ports.EventSubscriber` (above).
- No change to the ports of other modules: the glue decorators implement the existing `audit.Repository` and
  `execution.WorkerRegistry`.

## Application

- `Events.Publish(ctx, e)`: encodes, publishes with a 1 s timeout detached from `ctx` cancellation (the request may end
  first), logs `event publish failed` with type and error only.
- `Hub.Run(ctx)`: subscribes; reads messages and sends each to every client; on a lost subscription it logs, sends
  `stream.reset` to all clients, waits with backoff 100 ms, 200 ms … 5 s and subscribes again. `Hub.Join()` returns a
  client with a buffer of 64 or `ErrTooManyClients`; `client.Leave()` frees the slot. A client whose buffer is full is
  closed (its channel is closed, the others are not touched). `Hub.Close()` closes all the clients.
- The hub copies the message once per client; it never blocks on a client (non-blocking send).

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

- `GET /events` (`streamEvents`, scope `events:read`). The strict server needs a response object that writes the
  stream: `streamEventsResponse` implements the generated `VisitStreamEventsResponse(w http.ResponseWriter)`; it sets
  `Content-Type: text/event-stream`, `Cache-Control: no-cache`, `X-Accel-Buffering: no`, writes and flushes
  `retry`-less frames `event: <type>\ndata: <json>\n\n`, writes `: heartbeat\n\n` on a timer, and returns when the
  request context ends or the client channel is closed. It reaches the `http.Flusher` through `http.NewResponseController`.
- A request when the hub has no free slot is the problem `unavailable` (503), written before the headers of the stream.
- Redis: only the channel `aion:events` (PUBLISH and SUBSCRIBE); no key.

## Data changes (migrations)

None.

## API / contract changes (openapi.yaml, proto)

One operation, `GET /events`, answer 200 with `text/event-stream` (schema `string`), plus 401, 403 and 503. The table of
scopes and the description of `bearerAuth` list `events:read`. `api/schemathesis.toml` and the contract test skip only
`GET /events` (its answer never ends), through the exclusion of that operation in the Schemathesis command.

Shutdown: `httpserver.Serve` waits for open requests for the grace time, and a stream never ends by itself, so the
`stopping` callback of the API role also calls `Hub.Close()`, which ends every stream, before `server.Shutdown`
(AC-034-12). The `WriteTimeout` of the server stays unset, as it is today.

## Configuration

| Variable | Default | Meaning |
|---|---|---|
| `AION_EVENTS_QUEUE_POLL` | `5s` | how often the scheduler publishes the changed queue stats |
| `AION_SSE_HEARTBEAT` | `15s` | silence after which the stream sends a comment |
| `AION_SSE_MAX_CLIENTS` | `1000` | open streams per API instance |

Read in `internal/shared/config` with the other durations; invalid values stop the start with a clear error, like the
other settings.

## Dependencies added (exact versions, license)

None (go-redis, already in use, has `Publish` and `Subscribe`).

## Observability (metrics, logs, spans)

Logs only (metrics of the stream are phase 6): `event publish failed` (warn), `events subscription lost` (warn) and
`events subscription restored` (info), `sse client dropped: slow` (info). No log has the content of an event.

## Test strategy (unit / integration / contract / e2e)

- Unit: `Event.Encode` and the constructors (AC-001, 014), `Events.Publish` with a failing publisher (005), `Hub` with
  a fake subscriber: fan-out, order, slow client, limit, leave, close, resubscribe with `stream.reset` (008–010,
  012, 013); SSE handler with `httptest` and a fake hub: headers, frames, heartbeat with a short interval (006, 007);
  `database.AfterCommit` and the decorators with fakes (002, 003); poller diffing (004).
- Integration (testcontainers, real Redis and PostgreSQL): `cmd/aion` tests that start the API and scheduler roles and
  read the stream with a real HTTP client: task events after submit and cancel and none after a rollback (002),
  worker events (003), queue events (004), Redis stopped and started again (005, 013), two API instances (008),
  scopes (011), shutdown with an open stream (012).
- Contract: the existing test, with the operation `GET /events` skipped (015); the scope test that compares
  `Scopes()` with `api/openapi.yaml` gets `platform.Scopes()` (011); `fullToken` gets `events:read`.

## Risks and mitigations

- A stream holds a connection and the `ReadHeaderTimeout`/`IdleTimeout` of the server could close it: the stream
  writes heartbeats, and the test of AC-034-07 runs longer than the idle timeout is not needed since writes reset the
  activity; the integration test checks a stream stays open past a heartbeat.
- The response flush could be hidden by a middleware that wraps the writer: the rate limiter and the auth middleware
  run before the handler and do not wrap the writer; the test of AC-034-06 reads the first frame before the request ends.
- `AfterCommit` on an outer transaction that is retried: hooks are attached to each attempt, not shared.
- Duplicated `queue.stats` from two schedulers: harmless by design (spec edge case).
