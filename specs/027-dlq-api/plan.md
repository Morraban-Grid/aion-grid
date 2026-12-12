# 027 — Plan

## Modules and layers touched

- `tasks`: app (a new use case `DLQ`, a change of the dispatcher), ports (new repository methods),
  the postgres adapter and its sqlc queries, the HTTP adapter and the scope table. The domain
  already has `RetryFromDLQ` and `Discard` (ADR-0084, ADR-0085) and does not change.
- `identity`: the two scope constants, re-exported by its public `module.go`.
- `api/openapi.yaml` and the generated code, `internal/shared/api`.
- `cmd/aion`: the composition root passes the new dependencies; no new role.
- `README.md`.

## Domain changes (entities, states, errors)

None. `Task.RetryFromDLQ` (`failed|dead` to `queued`, attempts reset) and `Task.Discard`
(`failed|dead` to `cancelled`) are used as they are; any other state is a conflict, which the use case
turns into "skipped: not_in_dlq".

`identity/domain`: `ScopeDLQRead = "dlq:read"`, `ScopeDLQWrite = "dlq:write"`.

## Ports (new/changed interfaces)

`tasks/ports.TaskReader` (read side, no transaction needed):

- `ListDLQ(ctx, filter DLQFilter) ([]domain.Summary, error)`: the same page logic as `List`, with the
  status restricted to `failed` and `dead`.

`tasks/ports.DLQRepository` (joins the transaction of the context):

- `ClaimDLQ(ctx, ids []kernel.ID) ([]domain.Snapshot, error)`: the tasks of those identifiers that are
  `failed` or `dead`, locked with `for update skip locked`, so two admins at once never take the same task
  (the one that skips it reports `not_in_dlq`).
- `ClaimDLQByFilter(ctx, filter DLQSelection, limit int) ([]domain.Snapshot, error)`: the same for a
  filter, oldest first, up to `limit`.
- `CountDLQ(ctx, filter DLQSelection) (int, error)`: how many tasks still match (for `remaining`).
- `Exists` of `TaskReader` tells `not_found` from `not_in_dlq` for the identifiers that were not claimed.

`UpdateStatus` and `UpdateExecution` store the changes; the retry resets `attempt_count`, so it uses a new
`UpdateRetried(ctx, task)` that stores status, attempt count and update time and clears `finished_at`
(the state machine keeps `last_error`, ADR-0085). `OutboxWriter.Add` stores the enqueue event.

## Application

`tasks/app.DLQ` with `List`, `Retry`, `Discard`:

- `List` reuses the filter checks of `Queries.List` and forces the status to `failed` or `dead`. Any
  other `status` is a 422 on `status`.
- `Retry(ctx, selection, actor)` and `Discard(ctx, selection, actor)`:
  1. Check the selection: exactly one of `ids` (1 to 500, valid UUIDs; a malformed one is reported as
     `not_found`, not 422) or `filter`; the filter checks are those of the list.
  2. Per task, one transaction: claim, apply the transition, save, write the audit entry
     (`dlq_retry` or `dlq_discard`, actor = client id) and, for a retry, the outbox event.
     Doing it per task is why one failure does not undo the others.
  3. For `ids`, the repeated identifiers are removed first; each one that was not claimed is checked
     with `Exists`: `not_in_dlq` if it exists, `not_found` if not.
  4. For `filter`, one pass takes up to 500 tasks (claimed in batches inside their own
     transactions), then `remaining` = `CountDLQ` of the same filter.
  5. The answer is `{done: [...], skipped: [{id, reason}], remaining}`. `remaining` is 0 for `ids`.
- A database error aborts the call with that error (500); the tasks already finished stay finished
  and are reported by the repeated call as `not_in_dlq`.

`Dispatcher.dispatch` (spec 018): today it drops the event of any task that is not `pending`. It
now has a second case for a `queued` task (a retry from the DLQ): it publishes the job without the
`publish` transition and without a second audit entry, then marks the event published. Other states
are dropped as before. The job is built as before; `ErrAlreadyEnqueued` still counts as published.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

- Routes in `api/openapi.yaml`: `GET /dlq` (`listDlq`, `dlq:read`), `POST /dlq/retry` (`retryDlq`) and
  `POST /dlq/discard` (`discardDlq`), both `dlq:write`. Schemas `DlqSelection` (`ids` or `filter`
  with `oneOf`), `DlqFilter`, `DlqResult` (`done`, `skipped`, `remaining`), `DlqSkipped`. The list
  answer is the list of spec 013 (`TaskList`).
- `httpadapter` handlers translate the generated request objects to `app.DLQ`, and read the client
  id from the principal as the submit does. `Scopes()` gets the three routes.
- SQL in `db/queries/tasks.sql`: `ListDLQ`, `ClaimDLQByIDs`, `ClaimDLQByFilter`, `CountDLQ`,
  `UpdateTaskRetried`; `make generate` creates the Go code.
- 422 uses the problem format of spec 009 with the wrong fields.

## Data changes (migrations)

None. The existing index `(status, created_at)` serves the DLQ queries.

## API / contract changes (openapi.yaml, proto)

Three operations and four schemas, the scopes `dlq:read` and `dlq:write` in the security section and
in the text that explains the scopes. Contract tests of spec 013 gain the three endpoints.

## Configuration

None. The maximum of 500 is a constant of the module (ADR-0110).

## Dependencies added (exact versions, license)

None.

## Observability (metrics, logs, spans)

Info log per call: `dlq retried` or `dlq discarded` with `done`, `skipped` and `remaining` counts
and `client_id`; never the payload. The audit entries are the record per task.

## Test plan (unit / integration / contract / E2E per AC)

| AC | Tests |
|---|---|
| 01, 02 | unit tests of `DLQ.List` and its filter checks; HTTP tests of the list; integration test with the real database (states, order, pages, filters) |
| 03 | unit test of `Retry` (state, attempts, outbox event, audit) and an integration test that retries and checks that the relay publishes the job to the right queue |
| 04 | integration test with a worker: a `dead` chaos task is retried, runs again from attempt 1 and its old executions remain |
| 05 | unit and integration tests of `Discard` (`cancelled`, nothing published) |
| 06 | unit test of the filter with more than 500 tasks (500 changed, `remaining` the rest, repeat until 0, oldest first) and the empty filter |
| 07 | unit and integration tests with a mix of ids (not in the DLQ, unknown, malformed, repeated) and a repeated call |
| 08 | HTTP and unit tests of the 422 cases |
| 09 | integration test: two concurrent calls on the same tasks; each task changes once and the other call reports `not_in_dlq` |
| 10 | unit and integration tests of the audit entries (and none for skipped tasks) |
| 11 | HTTP tests with tokens without the scope, with `tasks:write` only, and without a token |
| 12 | unit test with a failing repository: nothing half saved; the HTTP answer is a 500 problem without details |
| 13 | contract tests of the three endpoints against a real database, and the scope table test of spec 014 |
| dispatcher | unit tests of the new `queued` case (published without transition) and of the dropped states |

## Risks and rollback

- A job of the retried task may still sit in Asynq (for example an archived one with the same id).
  `ErrAlreadyEnqueued` then counts as published and the task would wait. The worker finishes a job
  with `nil` when a task ends (spec 019), so the old job is gone; the integration test covers the
  normal path.
- The retry changes the dispatcher, which every task goes through. Its tests keep all the old cases.
- Clients created before this change cannot use the endpoints until they receive the new scopes.
- Rollback is reverting the pull request; tasks already retried stay `queued` and run normally.
