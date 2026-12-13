# ADR-0111 — The answer to a cancellation
Status: Accepted
Date: 2026-12-12
## Context
FR-025 to FR-027 say which tasks can be cancelled, but not what `POST /tasks/{id}/cancel` answers.
A task that is not running is cancelled at once; a running one has to be stopped by its worker,
which takes some time.
## Decision
- A task in `pending`, `scheduled`, `queued` or `retrying` becomes `cancelled` in the same request,
  and the answer is 200 with the task as `GET /tasks/{id}` shows it.
- A task in `running` stays `running`: the request is stored and the answer is 202 with the task.
  The task becomes `cancelled` when its handler stops. The same request sent again answers 202.
- A task in `succeeded`, `failed`, `dead` or `cancelled` answers 409 (FR-027), and one that does
  not exist, or whose identifier is not valid, answers 404.
- The scope is `tasks:write`, and every client can cancel every task, as every client can read
  every task (ADR-0093).
## Alternatives considered
Waiting in the request until the worker confirms; always answering 202.
## Consequences
A client that needs to know the end of a running task reads it later with `GET /tasks/{id}`.
