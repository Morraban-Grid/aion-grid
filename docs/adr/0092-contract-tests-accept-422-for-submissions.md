# ADR-0092 — Contract tests accept 422 for schema-valid submissions and lists
Status: Accepted
Date: 2026-12-05
## Context
Which payloads and options `POST /tasks` allows depends on the task type, which the registry
declares and `api/openapi.yaml` does not repeat. Schemathesis reports a request that fits the
contract and is answered 422 as a failure of its `positive_data_acceptance` check.
## Decision
For `POST /tasks` only, that check also accepts 422 (`api/schemathesis.toml`). Spec 013 adds
`GET /tasks`, where a cursor is only valid when this API made it (2026-12-06). Spec 027 adds the same
for `GET /dlq` (cursor) and `POST /dlq/retry` and `POST /dlq/discard`, whose body has exactly one of
`ids` and `filter` (2026-12-12). Every other check
and every other operation keep their defaults.
## Alternatives considered
Copying the task types and their payload schemas into the contract.
## Consequences
The contract tests would not notice a valid submission wrongly rejected with 422; the tests of
spec 012 cover which submissions are accepted.
