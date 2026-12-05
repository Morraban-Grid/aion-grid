# 009 — API contract, Problem Details and cursor pagination

Status: In progress
Phase: 1 · Requirements: FR-007, NFR-007, NFR-010 · ADRs: ADR-0025, ADR-0026, ADR-0077, ADR-0082

## Context and goal

The REST API is contract-first: `api/openapi.yaml` is written first and the server code is generated
from it. This feature creates the contract with the parts every endpoint shares, and makes `aion
api` answer errors in one single form, so that the following specs only add their endpoints.

## Scope

In scope:

- `api/openapi.yaml` (OpenAPI 3.1) with base path `/api/v1`, the problem response, the pagination
  parameters and page form, and the `X-Request-ID` header.
- Generation of the Gin strict server code with `oapi-codegen`, part of `make generate` and
  `make check-generate`.
- RFC 9457 Problem Details (`application/problem+json`) for every error of `aion api`, following
  ADR-0082.
- `X-Request-ID` on every response of `aion api`, including health endpoints.
- Cursor and page limit handling, shared by the lists of later specs.

Out of scope:

- Business endpoints. Each one is added to the contract by the spec that builds it (011 to 013).
- Authentication (spec 014), rate limiting (spec 015) and request size limits (spec 012).
- `traceparent` and `trace_id` values: they need tracing, which belongs to Phase 6.
- Contract tests with Schemathesis: added with the first business endpoint.
- The TypeScript client (dashboard, Phase 5) and CORS.

## User stories

- As a client developer, I want every error in the same form, so that I handle errors once.
- As an operator, I want an identifier on every response, so that I can find its log lines.

## Acceptance criteria

- AC-009-01 — Given `api/openapi.yaml`, when the generated code does not match it, then CI fails.
- AC-009-02 — Given `aion api`, when an unknown path is requested, then it answers 404 as a problem with `type`, `title`, `status`, `detail` and `instance`.
- AC-009-03 — Given a known path, when it is requested with a method it does not have, then it answers 405 as a problem.
- AC-009-04 — Given an application error of any kind, when a handler returns it, then the status and `type` follow ADR-0082, and field errors appear in `errors`.
- AC-009-05 — Given an unexpected error or a panic, when it happens in a handler, then the answer is a 500 problem without internal details and the cause is logged with the request identifier.
- AC-009-06 — Given any request to `aion api`, when it is answered, then the response has `X-Request-ID` chosen as in ADR-0082.
- AC-009-07 — Given a cursor produced for a creation time and identifier, when it is read back, then both are the same.
- AC-009-08 — Given an unreadable cursor or a limit outside 1 to 200, when a page is requested, then it is rejected as invalid input naming the field; without a limit it is 50.

## Edge cases and errors

- A problem never contains stack traces, SQL, addresses or secrets.
- A panic does not stop the process.
- Health endpoints keep their bodies and statuses (spec 007).

## Non-functional notes

- Security: this feature exposes no business data, so no endpoint needs a token yet (NFR-007).
- Response field names are `snake_case`; times are RFC 3339 UTC.

## Traceability

| AC | Requirement | Test(s) |
|---|---|---|
| AC-009-01 | §10.1 | `test_ac_009_01_stale_contract_code` |
| AC-009-02 | §10.1 | `TestAC_009_02_UnknownPath`, `TestAPIRoleUsesTheContractRouter` |
| AC-009-03 | §10.1 | `TestAC_009_03_WrongMethod` |
| AC-009-04 | §10.1 | `TestAC_009_04_ErrorKinds` |
| AC-009-05 | NFR-007 | `TestAC_009_05_InternalErrorsAndPanics` |
| AC-009-06 | §10.1 | `TestAC_009_06_RequestID`, `TestAPIRoleUsesTheContractRouter` |
| AC-009-07 | FR-007, §10.1 | `TestAC_009_07_CursorRoundTrip` |
| AC-009-08 | FR-007, §10.1 | `TestAC_009_08_InvalidPage` |

## Open questions

None.
