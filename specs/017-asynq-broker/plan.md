# 017 — Plan

## Modules and layers touched

`execution`: `domain`, `ports`, `adapters/asynq` (new), and `module.go` (public types). Also
`go.mod`/`go.sum`, `.go-arch-lint.yml` only if the checker asks for it, and the specs. Not touched:
`cmd/aion` (nothing calls the broker yet), `tasks`, `shared/config` (`AION_QUEUE_WEIGHTS` and
`AION_REDIS_URL` already exist).

## Domain changes (entities, states, errors)

`execution/domain` (standard library and `shared/kernel` only):

- `Queue`: `NewQueue(runtime, priority string) (Queue, error)`; `String()` gives `go.default`,
  `py.critical`, and so on. The runtime `go` gives the prefix `go` and `python` gives `py`; any other
  runtime or priority is an invalid-input error.
- `Weights{Critical, High, Default, Low int}` and `Queues(runtime string, weights Weights)
  (map[string]int, error)`: the four queues of a runtime with their weights, in the form that an
  Asynq server takes. A weight below 1 is refused.
- `Job{TaskID, Type string; Queue Queue; Payload []byte; Trace string; Timeout time.Duration;
  MaxRetry int; ProcessAt time.Time}` and `Job.Validate()`: an empty task id or type, a zero or
  negative timeout, a negative `MaxRetry` or an empty payload are invalid input. A zero or past
  `ProcessAt` means now.
- Errors: `ErrAlreadyEnqueued` and `ErrActive`, both `kernel.KindConflict`, to be tested with
  `errors.Is`.

## Ports (new/changed interfaces)

`execution/ports`:

```go
type Broker interface {
    Enqueue(ctx context.Context, job domain.Job) error
    Remove(ctx context.Context, queue domain.Queue, taskID string) error
}
```

`Enqueue` returns `ErrAlreadyEnqueued` when the task id is in the broker. `Remove` returns nil when
the task is not there or is already archived, `ErrActive` when it runs, and an error of kind
`unavailable` when the broker cannot be reached.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

`execution/adapters/asynq` (package `asynqadapter`, imports `github.com/hibiken/asynq`):

- `Broker{client *asynq.Client, inspector *asynq.Inspector}` built with `NewBroker(redis.UniversalClient)`
  from the client that the process already has (`asynq.NewClientFromRedisClient` and
  `NewInspectorFromRedisClient`); it does not close that client.
- `Enqueue`: validates the job, encodes the envelope, and calls `EnqueueContext` with
  `asynq.TaskID(job.TaskID)`, `Queue`, `Timeout`, `MaxRetry`, `ProcessAt` when in the future, and
  `Retention` left at zero (ADR-0099). `asynq.ErrTaskIDConflict` becomes `ErrAlreadyEnqueued`; any
  other error becomes `kernel.WrapError(KindUnavailable, "the broker is not available", err)`, so
  the message that a client could see has no address, and the cause (only for logs) has no password
  because go-redis never puts it in its errors.
- `Remove`: `GetTaskInfo`; state `active` gives `ErrActive`; `archived` and `completed` give nil
  without touching it; `ErrTaskNotFound` and `ErrQueueNotFound` give nil; other states call
  `DeleteTask`, and if that fails because the task became active meanwhile the state is read again
  and `ErrActive` is returned.
- `envelope.go`: `Encode(payload []byte, trace string) ([]byte, error)` and `Decode(data []byte)
  (payload []byte, trace string, err error)`. The wire form is JSON
  `{"v":1,"payload":<json>,"trace":"<text>"}`; `payload` is the JSON of the task, copied byte for
  byte (`json.RawMessage`); `Decode` refuses empty data, damaged JSON, a missing payload and any
  version other than 1.
- The type of the Asynq task is the task type of Aion (`chaos.run`, ...), so the worker can route
  by it.

## Data changes (migrations)

None. Redis keys are the ones of Asynq (`asynq:{<queue>}:...`).

## API / contract changes (openapi.yaml, proto)

None.

## Dependencies added (exact versions, license)

- `github.com/hibiken/asynq` v0.26.0 (MIT, released 2026-02-03). It needs `github.com/redis/go-redis/v9`
  v9.14.1 or newer (the repository has v9.24.1), and pulls `github.com/google/uuid`,
  `github.com/robfig/cron/v3`, `github.com/spf13/cast`, `golang.org/x/time` and
  `google.golang.org/protobuf` (all MIT, BSD or Apache-2.0). Added to `go.mod`: asynq v0.26.0,
  `github.com/robfig/cron/v3` v3.0.1 and `github.com/spf13/cast` v1.10.0; `golang.org/x/time` rises
  from v0.11.0 to v0.14.0.
- Only `adapters/asynq` imports it, and the architecture check enforces that.

## Observability (metrics, logs, spans)

None here. The trace context travels in the envelope; the relay logs publishing (spec 018).

## Test plan (unit / integration / contract / E2E per AC)

Unit tests (no Docker) for the domain and the envelope; integration tests (tag `integration`) for
the adapter against a Redis container, with a real `asynq.Server` that the test starts.

- AC-017-01: `TestAC_017_01_EnqueueAndReceive` (integration: a server on `go.default` gets the task
  with the same id, type, payload and trace).
- AC-017-02: `TestAC_017_02_QueueNames` (unit: the eight names; unknown runtime and priority).
- AC-017-03: `TestAC_017_03_Weights` (unit: the map of weights, a weight of 0 refused) and
  `TestAC_017_03_WeightedConsumption` (integration: one worker, 30 critical and 30 low tasks; at least
  12 of the first 20 handled are critical; expected about 18, so the margin is wide).
- AC-017-04: `TestAC_017_04_RuntimesAreSeparate` (integration: a server on `go.*` never gets a `py.*` job,
  while a server on `py.*` does).
- AC-017-05: `TestAC_017_05_AlreadyEnqueued` (integration: the second `Enqueue` returns
  `ErrAlreadyEnqueued`, one delivery).
- AC-017-06: `TestAC_017_06_Delayed` (integration: `ProcessAt` two seconds ahead; not delivered after
  one second, delivered after three; a past `ProcessAt` is delivered at once).
- AC-017-07: `TestAC_017_07_Remove` (integration: pending, scheduled and retry are removed and never
  delivered; a missing task and an archived one give nil, and the archived one is still there; an
  active one gives `ErrActive` and finishes).
- AC-017-08: `TestAC_017_08_TimeoutAndRetries` (integration: the handler context has the deadline of
  the timeout; with `MaxRetry` 2 the handler runs 3 times and the task ends archived; the server uses
  a retry delay of 10 ms in the test).
- AC-017-09: `TestAC_017_09_Redis8` (integration: `INFO server` reports `redis_version:8.`; the container is
  `redis:8.12.0-alpine`, the same as the other integration tests, and all of the above run on it).
- AC-017-10: `TestAC_017_10_BrokerDown` (unit with a client on a closed port: kind unavailable, the
  message has no address, the error has no password).
- AC-017-11: `TestAC_017_11_Envelope` (unit: round trip; empty, damaged, no payload, version 2 are
  refused; a payload with unicode and large size comes back identical), and `TestJobValidate`.
- Coverage of `execution/domain` stays at least 80 % (planned 100 %). The adapter is covered by the
  integration tests, as the other adapters are.

## Risks and rollback

- Asynq is a 0.x library: a minor update can change behavior. The version is pinned and updated by hand
  (ADR-0073); the integration tests are the safety net.
- The weighted test is statistical; the margin makes a false failure practically impossible, and it is
  the only test that depends on chance.
- The behavior of `DeleteTask` when a task becomes active between reading and deleting is covered by
  re-reading the state, but it cannot be tested without races; the test only covers the two ends.
- Rollback: nothing calls the broker, so removing the adapter and the dependency changes nothing else.

## Commits

1. `docs: add plan and tasks for 017`
2. `test(execution): add broker tests`
3. `feat(execution): add the Broker port and its Asynq adapter`
