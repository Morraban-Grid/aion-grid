# 030 — Plan

## Modules and layers touched

- `execution`: `Runner` (one log line), `Presence` (a bound for the saves of the registry).
- `cmd/aion`: the time budget of the stop of the worker (`worker.go`), as a function that a test can read.
- Tests of `cmd/aion`, `execution/app` and `tasks/app`.
- README.

No migration, no API, no port, no dependency. The fixes below are the ones that the first run of the tests is
expected to show; if the tests find another problem, it is fixed in the same pull request and written here.

## Domain changes (entities, states, errors)

None. The transitions that a stop uses (`Requeue`, `ConfirmCancellation`) and the rule of a stored
cancellation request (ADR-0112) exist.

## Ports (new/changed interfaces)

None.

## Application

- `Runner.Run`: when an attempt ends interrupted, an info log `attempt interrupted: the task goes back to its
  queue` with `task_id`, `attempt` and `worker_id` (never the payload). The verdicts and the changes of the
  task are as before.
- `Presence.save`: each save of a status has its own timeout of 2 s (`statusTimeout`), so that a database that
  does not answer cannot make the stop longer than its budget.
- The budget of the stop (`stopBudget(grace)` in `cmd/aion/worker.go`):
  - the handlers get `grace - reserve`, where the reserve is `min(saveTimeout + statusTimeout + 1 s, grace / 2)`:
    time to save the interrupted attempts (5 s), the status of the worker (2 s) and the shutdown of Asynq (1 s);
  - with the default grace of 30 s the handlers get 22 s; with 3 s, 1.5 s.
  - The function replaces the expression `ShutdownGrace - min(maxSaveTime, ShutdownGrace/2)` of today.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

None. One change of the composition root (`cmd/aion/main.go`), found by the test of AC-030-09: the health server
used to close at the signal, before the worker drained, so `/readyz` never answered 503 and a liveness probe
would have failed during the drain. The roles with background work (`worker`, `scheduler`) now keep serving
the health endpoints until that work ends, and answer not ready from the signal on; `api` is as before.

## Data changes (migrations)

None.

## API / contract changes (openapi.yaml, proto)

None.

## Configuration

None. `AION_SHUTDOWN_GRACE` keeps its meaning and its default (30 s).

## Dependencies added (exact versions, license)

None.

## Observability (metrics, logs, spans)

The log of the interrupted attempt above. `worker draining` and `worker stopped` come from spec 029.

## Test plan (unit / integration / contract / E2E per AC)

| AC | Tests |
|---|---|
| 01 | integration: `AC_019_13` is extended in a new test with the row of the registry (`stopped`, count 0) and the exit code |
| 02 | integration: a handler that waits for its context, with `max_retries` 0: `queued`, execution `requeued`, `attempt_count` unchanged, one audit entry `requeue` by `worker`; unit tests of `Attempts` for the audit entry and the count |
| 03 | integration: a handler that ignores its context (`chaos.run` with `ignore_cancellation`): the stop ends and the task is requeued; unit test of `Runner` with a handler that never returns |
| 04 | integration: a stop with a grace of 4 s and a handler that never returns ends in less than the grace, measured from the signal; unit test of `stopBudget` (the handlers' share plus the reserve is never more than the grace, for 1 s up to 5 min) |
| 05 | unit test of `Runner`: a draining runner returns `VerdictRequeue` without calling `Begin`; integration: a job published after the signal stays `queued` and is run by the next worker |
| 06 | integration: after the stop a second worker runs the task as attempt 2 (`1:requeued 2:succeeded`) |
| 07 | integration: a constraint that refuses the status `queued` makes the save of the interrupted attempt fail; the stop ends inside the grace, the task stays `running` with its open execution, an error is logged |
| 08 | integration: a running task with a stored request and a stop becomes `cancelled`, execution `cancelled`; unit test of `Attempts.finish` with an interrupted ending and a request (exists as a case of spec 028; kept here by name) |
| 09 | integration: the logs hold `worker draining`, the line of the interrupted task and `worker stopped`, and `/readyz` of the worker answers 503 after the signal while the drain lasts; unit test of the log of the `Runner` (no payload) |

## Risks and rollback

- A shorter share for the handlers (22 s instead of 25 s with the default grace) means that a handler that
  needs between 22 and 25 s is requeued by a stop. It is the price of finishing inside the 30 s of NFR-012.
- A test that measures time is tolerant: it asserts "less than the grace" with a grace of 4 s and a handler that
  never returns, not an exact time.
- Rollback: revert the pull request; the behaviour returns to the one of spec 019.
