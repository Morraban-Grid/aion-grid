# 045 — Plan

## Modules and layers touched

- `web/src/lib/events/`: the stream of events (`fetch`, parsing, reconnection) and what each event makes old.
- `web/src/routes/tasks/`: the list, the detail and the form; `web/src/routes/queues/`: the queues.
- `web/src/lib/role.ts`: who can act, from `GET /auth/me`.
- `web/src/app`: the routes, only two screens in the navigation, `/` leads to `/tasks`, one stream per page.

## Domain changes (entities, states, errors)

None.

## Ports (new/changed interfaces)

None.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

No new route. Uses `/tasks`, `/tasks/{id}`, `/tasks/{id}/executions`, `/tasks/{id}/cancel`, `/task-types`,
`/queues`, `/queues/{name}/pause`, `/queues/{name}/resume` and `/events`.

## Data changes (migrations)

None.

## Error handling and idempotency

- The form sends one `Idempotency-Key` for each thing written, so that pressing twice creates one task.
- A task can be cancelled while its status is not `succeeded`, `failed`, `dead` or `cancelled`; the API decides.
- Events read again at most once a second, which stays under the limit of requests of a user (20 per second).
- Reconnection waits 1, 2, 4 and up to 30 seconds.

## Observability (logs, metrics, spans)

No new logs.

## Test strategy

| AC | Tests |
|---|---|
| 04, 10 | Vitest of `lib/events` with a stand-in stream and a fake clock |
| 01 to 03, 05 to 09, 11, 12 | Vitest and Testing Library of the screens with a stand-in of `fetch` |
| 13 | by hand in a real browser, with the steps written in the README |

The stream through nginx is checked in the same manual run.

## New dependencies (pinned versions and license)

None.

## Risks

- A proxy could hold the events: the API already answers `X-Accel-Buffering: no`.
- nginx closes a silent connection after 60 s; the heartbeat of 15 s keeps it open.
