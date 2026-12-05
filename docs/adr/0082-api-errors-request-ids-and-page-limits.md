# ADR-0082 — API errors, request identifiers and page limits
Status: Accepted
Date: 2026-12-05
## Context
ADR-0025 fixes RFC 9457 and cursor pagination, but not the values of the problem `type`, the status
of each error kind, how `X-Request-ID` is chosen or what happens with a page limit out of range.
## Decision
- `type` is `urn:aion:problem:<name>` and `title` is fixed per name.

  | Case | Name | Status |
  |---|---|---|
  | request that cannot be read (bad JSON or parameter syntax) | `bad_request` | 400 |
  | `unauthenticated` | `unauthenticated` | 401 |
  | `forbidden` | `forbidden` | 403 |
  | `not_found`, unknown path | `not_found` | 404 |
  | known path, wrong method | `method_not_allowed` | 405 |
  | `conflict` | `conflict` | 409 |
  | `invalid_input` | `invalid_input` | 422 |
  | `rate_limited` | `rate_limited` | 429 |
  | `internal`, any other error, panic | `internal` | 500 |

- `X-Request-ID` of the request is kept when it has 1 to 128 characters among letters, digits,
  `.`, `_` and `-`. Otherwise a UUIDv7 is generated.
- A `limit` outside 1 to 200 is rejected as `invalid_input`; it is not adjusted. The default is 50.
## Alternatives considered
`about:blank` as type; 400 for every invalid input; always generating the identifier; adjusting
the limit silently.
## Consequences
Clients can branch on `type`. A new error kind needs a row in this table.
