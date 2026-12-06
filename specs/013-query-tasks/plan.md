# 013 — Plan

## Modules and layers touched

`tasks` (domain, ports, app, adapters, `module.go`), `execution` (first, small read side: domain,
ports, app, adapters, `module.go`), `cmd/aion`, `api/`, `db/queries`, `sqlc.yaml`.

## Domain changes (entities, states, errors)

- `tasks/domain`: `Summary` (the list item of ADR-0094).
- `execution/domain`: `Execution{ID, TaskID, AttemptNumber, WorkerID, StartedAt, FinishedAt,
  Outcome, Error}`. The `execution` module owns the executions (§7.3); the `tasks` endpoint asks it
  through its public API.

## Ports (new/changed interfaces)

- `tasks/ports`: `TaskReader{Get, Exists, List(filter)}` and `TaskFilter` (status, type, priority,
  created range, position after a cursor, limit).
- `execution/ports`: `Repository{ListByTask}`.
- `tasks/app`: `ExecutionLister{ListByTask}`, satisfied by the `execution` module.

## Application

- `tasks/app.Queries`: `Get(id)` (not found when missing), `List(request)` and
  `Executions(id)`.
- `List` checks every filter at once (status, priority, times, `created_from` not after
  `created_to`, limit, cursor), asks for one item more than the limit to know whether there is a
  next page, and builds `next_cursor` from the last item of the page (`kernel.EncodeCursor`).
- `execution/app.History`: reads the executions of a task.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

- `tasks/adapters/http`: `GetTask`, `ListTasks`, `ListTaskExecutions`. An identifier that is not a
  UUID answers 404 without reaching the database.
- `tasks/adapters/postgres`: `Get`, `Exists`, `List`. The list is one query with optional filters,
  ordered by `(created_at, id)` descending and positioned with a row comparison.
- `execution/adapters/postgres`: executions of a task by `(task_id, attempt_number)`.
- `db/queries/tasks.sql`: `ListTasks`, `TaskExists`; `db/queries/executions.sql`: `ListExecutions`;
  `sqlc.yaml`: third output for `execution`.
- `cmd/aion`: role `api` builds the `execution` module and gives the readers to `tasks`.

## Data changes (migrations)

None.

## API / contract changes (openapi.yaml, proto)

`GET /tasks`, `GET /tasks/{id}`, `GET /tasks/{id}/executions` (operations `listTasks`, `getTask`,
`listTaskExecutions`, no security). Schemas `Task`, `TaskSummary`, `TaskPage`, `Execution`,
`ExecutionPage`. The time filters are declared as strings of format `date-time` read as Go strings
(`x-go-type`), so that a malformed one is answered 422 as AC-013-06 asks and not 400 by the
generated code.

## Build and CI

- `.go-arch-lint.yml`: `execution-adapters` may use `shared-database` and itself, as the others.
- `README.md`: the three queries.
- `api/schemathesis.toml`: `GET /tasks` also accepts 422 for schema-valid requests, because a cursor
  is only valid when the API made it (ADR-0092, extended with the owner's approval).
- `api/openapi.yaml`: the cursor has at least 1 character (found by Schemathesis).

## Dependencies added (exact versions, license)

None.

## Observability (metrics, logs, spans)

No new log lines. Failures are logged with the request identifier by the problem writer.

## Test plan (unit / integration / contract / E2E per AC)

| AC | Test | Level |
|---|---|---|
| AC-013-01 | `TestAC_013_01_GetTask` | unit (HTTP) and integration |
| AC-013-02 | `TestAC_013_02_NotATask` | unit (HTTP) |
| AC-013-03 | `TestAC_013_03_ListNewestFirst` | integration |
| AC-013-04 | `TestAC_013_04_Pages` (includes tasks with the same creation time), `TestListPageLogic` | integration and unit |
| AC-013-05 | `TestAC_013_05_Filters` | integration |
| AC-013-06 | `TestAC_013_06_InvalidQuery` | unit |
| AC-013-07 | `TestAC_013_07_EmptyList` | integration |
| AC-013-08 | `TestAC_013_08_Executions`, `TestHistory` | integration and unit |
| AC-013-09 | `TestAC_013_09_DatabaseDown` | unit (`cmd/aion`) |
| AC-013-10 | `TestAC_011_09_Contract`, with a few tasks stored first | integration |

## Commits

On branch `feat/013-query-tasks`:

1. `docs: add spec, plan, tasks, ADR-0093 and ADR-0094 for 013`
2. `test(tasks): add task query tests`
3. `feat(execution): add the executions reader`
4. `feat(tasks): add the task queries`

## Risks and rollback

- Schemathesis generates dates that fit `date-time` but that Go refuses (such as a leap second).
  If it finds one, parsing is made to accept it before anything else; no check is changed without
  asking the owner.
- The list query with optional filters may use a general plan; v1 volumes do not need more and
  NFR-001 is measured in Phase 7.
- Rollback: revert the squash commit.
