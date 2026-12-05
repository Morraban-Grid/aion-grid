# 009 — Plan

## Modules and layers touched

`api/` (new), `shared/{api,kernel}` and `cmd/aion`. No module changes.

## Domain changes (entities, states, errors)

None. The error kinds of ADR-0077 do not change.

## Ports (new/changed interfaces)

None. In `shared/kernel` (standard library only):

- `EncodeCursor(createdAt, id)` and `DecodeCursor(text)`: base64url of the UTC time and the id.
- `PageLimit(requested *int)`: 50 when absent, an `invalid_input` error outside 1 to 200.
- `WithRequestID` and `RequestID`; `request_id` joins the correlation fields of the logs.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

`shared/api`, next to the generated code, so that both use the same `Problem` type (ADR-0083):

- `NewRouter(logger, ids)`: a Gin router with the request identifier, recovery from panics, and
  problems for unknown paths and wrong methods.
- `WriteError(context, error)`: turns an error into the problem of ADR-0082. It logs the cause of
  500 answers and never sends it.

`cmd/aion`: the `api` role serves this router, with `/healthz` and `/readyz` passed to the
`platform` handler. The other roles do not change. The generated server interface has no operations
yet, so nothing is registered from it; its error hooks are connected by the first endpoint.

## Data changes (migrations)

None.

## API / contract changes (openapi.yaml, proto)

`api/openapi.yaml`, OpenAPI 3.1, server `/api/v1`, no paths. Components:

- schemas `Problem` (`type`, `title`, `status`, `detail`, `instance`, `errors[]`, `trace_id`),
  `FieldError` and `Page` (`next_cursor`, null on the last page);
- parameters `Limit` and `Cursor`;
- header `X-Request-ID` and response `Problem` (`application/problem+json`).

## Build and CI

| Item | Content |
|---|---|
| `api/oapi-codegen.yaml` | Gin strict server and models, unused components kept; `make generate` writes `internal/shared/api/openapi.gen.go` |
| `make generate` | also runs oapi-codegen |
| `make check-generate` | also generates into `bin/` and fails if it differs from the committed file |
| `.go-arch-lint.yml` | component `api-contract` (ADR-0083) |
| CI | no change: `lint-go` already runs `make check-generate` |

## Dependencies added (exact versions, license)

| Module | Version | License | Use |
|---|---|---|---|
| `github.com/oapi-codegen/oapi-codegen/v2` | v2.9.0 | Apache-2.0 | code generation, run with `go run`, not added to `go.mod` |

The generated code only imports Gin, which is already a dependency.

## Observability (metrics, logs, spans)

`request_id` in log lines written while answering a request. One error log for each 500 answer.
No metrics or spans.

## Test plan (unit / integration / contract / E2E per AC)

| AC | Test | Level |
|---|---|---|
| AC-009-01 | `test_ac_009_01_stale_contract_code` in `tests/repo`: a changed contract in a temporary copy makes `make check-generate` fail | repository check |
| AC-009-02 | `TestAC_009_02_UnknownPath` | unit |
| AC-009-03 | `TestAC_009_03_WrongMethod` | unit |
| AC-009-04 | `TestAC_009_04_ErrorKinds` (one case per row of ADR-0082) | unit |
| AC-009-05 | `TestAC_009_05_InternalErrorsAndPanics` | unit |
| AC-009-06 | `TestAC_009_06_RequestID` | unit |
| AC-009-07 | `TestAC_009_07_CursorRoundTrip` | unit |
| AC-009-08 | `TestAC_009_08_InvalidPage` | unit |

Also `TestAPIRoleUsesTheContractRouter` in `cmd/aion`: problem on an unknown path and
`X-Request-ID` on `/healthz` of a running `api` role. The 400 `bad_request` row is checked through
`shared/api`, as no operation reads parameters yet.

## Commits

On branch `feat/009-openapi-contract`:

1. `docs: add spec, plan, tasks, ADR-0082 and ADR-0083 for 009`
2. `test(api): add problem details, request id and pagination tests`
3. `feat(api): add the api contract, problem details and cursor pagination`

## Risks and rollback

- The generated server is not exercised until the first endpoint.
- Rollback: revert the squash commit.
