# 017 — Asynq broker adapter
Status: In progress
Phase: 2 · Requirements: FR-017, NFR-006 · ADRs: ADR-0013, ADR-0017, ADR-0036, ADR-0069, ADR-0099

## Context and goal

Tasks are stored in PostgreSQL, but they run from queues in Redis. This feature adds the `Broker`
port of the `execution` module and its adapter on Asynq, so that later specs can publish tasks to
the right queue and remove them. It also proves that Asynq works with Redis 8. Nothing calls it yet:
the outbox relay (spec 018) and the workers (spec 019) will.

## Scope

In scope:

- The port `Broker` with `Enqueue` and `Remove`, its job type and its errors (ADR-0099).
- The queue names: `go.critical`, `go.high`, `go.default`, `go.low`, and `py.*` the same way, and
  the weights of `AION_QUEUE_WEIGHTS` for the queues of one runtime.
- The Asynq adapter, using the Redis client that the process already has.
- The envelope that Asynq carries: the payload of the task and the trace context, with a version.
- Options of a job: the task id as the Asynq id, the timeout, the maximum retries, and the time to
  run (`process_at`).
- Integration tests against Redis 8 with a real Asynq server in the test.

Out of scope:

- The outbox relay (spec 018) and the worker role and its middleware (spec 019).
- The retry delay function, the dead letter queue screens and retrying from them.
- Stopping a task that is running, pausing queues and queue statistics.
- The Python gateway (specs 035 and 036).
- Calling the adapter from `cmd/aion`; it is wired when the relay needs it.

## User stories

- As a developer of the relay, I want to publish a task to its queue and be told when it was
  already published, so that publishing twice is harmless.
- As an operator, I want each runtime to have its own queues with the configured weights, so that
  Go workers never take Python tasks and critical tasks go first.

## Acceptance criteria

- AC-017-01 — Given a job for the runtime `go` and priority `default`, when it is enqueued, then an Asynq server that listens to `go.default` receives it with the Aion task id as its Asynq id, the task type, and the same payload and trace context.
- AC-017-02 — Given every runtime (`go`, `python`) and every priority (`critical`, `high`, `default`, `low`), when the queue is named, then it is `go.<priority>` or `py.<priority>`, and any other runtime or priority is refused.
- AC-017-03 — Given the weights of `AION_QUEUE_WEIGHTS`, when the queues of a runtime are asked for, then the four queues of that runtime come with their weights, and a server that listens to them takes critical tasks more often than low ones.
- AC-017-04 — Given jobs for `go.*` and for `py.*`, when a server listens only to `go.*`, then it never receives a `py.*` job.
- AC-017-05 — Given a task that is already in the broker, when it is enqueued again, then `ErrAlreadyEnqueued` is returned and the task is delivered only once.
- AC-017-06 — Given a job with `process_at` in the future, when it is enqueued, then it is not delivered before that time and it is delivered after it.
- AC-017-07 — Given a task that waits or is scheduled, when it is removed, then it is never delivered; removing a task that is not there is not an error; and removing one that is running returns `ErrActive` and does not stop it.
- AC-017-08 — Given a job with a timeout and a maximum of retries, when the handler waits longer than the timeout, then its context ends at the timeout, and when it fails it is retried that many times and then archived.
- AC-017-09 — Given a Redis 8 server, when the tests above run, then they pass, and one test checks that the server is version 8.
- AC-017-10 — Given Redis cannot be reached, when a job is enqueued, then the error is of the kind unavailable, its message does not show the address, and nothing in the error shows the password.
- AC-017-11 — Given an envelope that is damaged, empty or of another version, when it is read, then it is refused with an error, and a good one gives back the payload and trace context that were written.

## Edge cases and errors

- A payload is carried as it is (up to the limit of `AION_MAX_PAYLOAD`, which the API checks); the
  adapter does not change it.
- A `process_at` in the past or zero means "now".
- A timeout that is zero or negative, a maximum of retries below zero, or an empty task id or type
  are refused before reaching Redis.
- A completed task is not kept in Redis (no retention), as ADR-0099 says.
- Removing a task in the retry state removes it too; archived (dead) tasks are not touched.

## Non-functional notes

- Reliability: the adapter never loses a job that Redis accepted; an error means it was not stored.
- Security: Redis addresses and passwords are never in errors or logs.
- Observability: the trace context travels in the envelope (NFR-011); logging of publishing belongs
  to the relay.

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-017-01 | FR-017 | `TestAC_017_01_EnqueueAndReceive` |
| AC-017-02 | FR-017 | `TestAC_017_02_QueueNames` |
| AC-017-03 | FR-017 | `TestAC_017_03_Weights`, `TestAC_017_03_WeightedConsumption` |
| AC-017-04 | FR-017 | `TestAC_017_04_RuntimesAreSeparate` |
| AC-017-05 | NFR-006 | `TestAC_017_05_AlreadyEnqueued`, `TestErrorsAreConflicts` |
| AC-017-06 | FR-017 | `TestAC_017_06_Delayed` |
| AC-017-07 | FR-017 | `TestAC_017_07_Remove` |
| AC-017-08 | FR-017 | `TestAC_017_08_TimeoutAndRetries`, `TestJobValidate`, `TestEnqueueRefusesAnInvalidJobBeforeRedis` |
| AC-017-09 | FR-017 | `TestAC_017_09_Redis8` |
| AC-017-10 | NFR-006 | `TestAC_017_10_BrokerDown` |
| AC-017-11 | FR-017 | `TestAC_017_11_Envelope`, `TestJobValidate` |

## Open questions
- None.
