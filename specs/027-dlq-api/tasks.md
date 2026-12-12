# 027 — Tasks

- [x] T1 Write failing tests for AC-027-01 to AC-027-13
- [x] T2 Add the scopes `dlq:read` and `dlq:write`, the ports, the SQL queries and the postgres methods
- [x] T3 Add `app.DLQ` (list, retry, discard) and the new case of the dispatcher
- [x] T4 Add the three endpoints to `api/openapi.yaml`, regenerate, add the handlers and the scope table; update the README
- [x] T5 Run all checks locally (lint, arch-lint, unit and integration tests, coverage, generated code)
- [x] T6 Check CI
- [x] T7 Update the traceability table and spec status

Definition of done: all ACs green in CI, coverage gate passes, docs updated.
