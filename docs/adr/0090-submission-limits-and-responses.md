# ADR-0090 — Submission limits and responses
Status: Accepted
Date: 2026-12-05
## Context
The design fixes the statuses of a submission and a maximum payload size, but not the answer of a
repeated key, the status of an oversized request, the form of `Idempotency-Key` or what happens
with unknown fields.
## Decision
- A new task answers 202 and a repeated key answers 200, both with `{"id", "status"}`. For a
  repeated key, `status` is the current one of the original task.
- A payload over `AION_MAX_PAYLOAD` (256 KiB), or a body over that limit plus 16 KiB, answers 413
  with the problem `urn:aion:problem:content_too_large`, a new row of the table of ADR-0082 and a
  new error kind (ADR-0077).
- `Idempotency-Key` is optional; when sent it has 1 to 255 visible ASCII characters.
- A field of the body that the contract does not have, or one with the wrong kind of value, is
  rejected as `invalid_input`.
- A body that is not a JSON object, or not sent as `application/json`, answers 400.
## Alternatives considered
422 for oversized requests; ignoring unknown fields; repeating the full task on a repeated key.
## Consequences
A misspelt optional field is reported instead of silently taking the default.
