# 010 — Plan

## Modules and layers touched

`internal/tasks/domain` only, plus `docs/SPEC.md`. No other module uses tasks yet, so
`tasks/module.go` does not change.

## Domain changes (entities, states, errors)

Files: `doc.go` (kept), `status.go` (`Status`, `Priority`), `task.go` (entity and creation),
`transitions.go` (state machine).

- `Task` keeps its fields private, so no other package can set its state. `Snapshot()` returns a
  copy of all the data of §6.1; `Status()` returns the state.
- `NewTask(params, ids, clock)`: `params` has type, client id, priority, payload, optional
  `process_at`, timeout, max retries, optional idempotency key and optional trace id. Times are
  kept in UTC. Defaults are not applied here: they belong to the registry (spec 011).
- Transitions are methods that take the current time and return `Transition{From, To, At}`:

| Method | From | To |
|---|---|---|
| `Publish` | `pending` | `scheduled` if `process_at` is in the future, else `queued` |
| `Release` | `scheduled`, once `process_at` is reached | `queued` |
| `Start` | `queued` | `running`; `attempt_count` + 1 |
| `Succeed(result, refs)` | `running` | `succeeded` |
| `FailRetryable(message)` | `running` | `retrying` if `attempt_count` <= `max_retries`, else `dead` |
| `FailPermanent(message)` | `running` | `failed` |
| `Requeue` | `running` | `queued`; `attempt_count` − 1 |
| `BackoffElapsed` | `retrying` | `queued` |
| `Cancel` | `pending`, `scheduled`, `queued`, `retrying` | `cancelled` |
| `ConfirmCancellation` | `running` | `cancelled` |
| `RetryFromDLQ` | `failed`, `dead` | `queued`; `attempt_count` = 0, finish time removed |
| `Discard` | `failed`, `dead` | `cancelled` |

- `finished_at` is set on entering `succeeded`, `failed`, `dead` or `cancelled`.
- `last_error` is set by both failures and is not cleared by later transitions.
- The result is optional, valid JSON and at most 65,536 bytes as received. References are
  non-empty strings. Byte slices and lists are copied in and out.
- Errors are `kernel.Error`: `invalid_input` with fields named as in the API (`type`,
  `client_id`, `priority`, `timeout_seconds`, `max_retries`, `payload`, `result`,
  `result_refs`), and `conflict` for a transition that is not allowed.

## Ports (new/changed interfaces)

None. `NewTask` uses `kernel.Clock` and `kernel.IDGenerator`.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

None. Rebuilding a task from stored data is added by spec 012, with the repository.

## Data changes (migrations)

None.

## API / contract changes (openapi.yaml, proto)

None.

## Documentation

`docs/SPEC.md` §6.2: add `failed → cancelled` and `dead → cancelled` (discarded from DLQ), the
reset of retries on a DLQ retry, and references to ADR-0084 and ADR-0085.

## Dependencies added (exact versions, license)

None.

## Observability (metrics, logs, spans)

None: the domain does not log. Transitions are returned so that the application can audit them.

## Test plan (unit / integration / contract / E2E per AC)

All are unit tests in `internal/tasks/domain`, using `kerneltest`.

| AC | Test |
|---|---|
| AC-010-01 | `TestAC_010_01_NewTask` |
| AC-010-02 | `TestAC_010_02_InvalidTask` |
| AC-010-03 | `TestAC_010_03_PublishAndRelease` |
| AC-010-04 | `TestAC_010_04_Start` |
| AC-010-05 | `TestAC_010_05_Succeed` |
| AC-010-06 | `TestAC_010_06_RetryableFailure` |
| AC-010-07 | `TestAC_010_07_PermanentFailure` |
| AC-010-08 | `TestAC_010_08_Requeue` |
| AC-010-09 | `TestAC_010_09_Cancel` |
| AC-010-10 | `TestAC_010_10_RetryFromDLQ` |
| AC-010-11 | `TestAC_010_11_Discard` |
| AC-010-12 | `TestAC_010_12_EveryStateAndOperation` (9 states × 12 operations) |
| AC-010-13 | `TestAC_010_13_TransitionReport` |

## Commits

On branch `feat/010-task-domain`:

1. `docs: add spec, plan, tasks, ADR-0084 and ADR-0085 for 010`
2. `test(tasks): add task entity and state machine tests`
3. `feat(tasks): add the task entity and state machine`

## Risks and rollback

- A later feature may need a transition that is missing; it needs a new ADR and spec change.
- Rollback: revert the squash commit; nothing is stored.
