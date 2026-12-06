# ADR-0087 — Declaration of `chaos.run`, limits and the task type list
Status: Accepted
Date: 2026-12-05
## Context
The design names what `chaos.run` can do and the values every type declares, but not the payload
fields, the maximum timeout or the largest `max_retries` a client may ask for.
## Decision
- Payload of `chaos.run`: an object with these optional fields and no others. `{}` does nothing and
  succeeds.

  | Field | Type | Default | Meaning for the handler (spec 021) |
  |---|---|---|---|
  | `sleep_ms` | integer, 0 to 3600000 | 0 | wait this long; longer than the timeout exceeds it |
  | `fail_times` | integer, 0 to 100 | 0 | fail the first N attempts with a retryable error |
  | `fail_permanently` | boolean | false | fail with a permanent error |
  | `panic` | boolean | false | panic |
  | `ignore_cancellation` | boolean | false | keep running when asked to stop |

- `chaos.run`: runtime `go`, priority `default`, default timeout `AION_DEFAULT_TIMEOUT` (5 min),
  maximum timeout 1 hour, default max retries `AION_DEFAULT_MAX_RETRIES` (5).
- A client may ask for `max_retries` from 0 to 100, for any type.
- Schemas use JSON Schema draft 2020-12.
- `GET /api/v1/task-types` returns every type in one page, `{"items": [...], "next_cursor": null}`,
  without `limit` or `cursor`: the list is short and fixed.
## Alternatives considered
No maximum for `max_retries`; a longer maximum timeout; paginating the type list.
## Consequences
A start with `AION_DEFAULT_TIMEOUT` over 1 hour or `AION_DEFAULT_MAX_RETRIES` over 100 fails.
