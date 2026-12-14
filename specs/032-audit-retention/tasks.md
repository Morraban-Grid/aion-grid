# 032 — Tasks

- [x] T1 Write failing tests for AC-032-01 to AC-032-15
- [x] T2 Add the migration 00005, the SQL queries, the scope `audit:read` and the task type `system.retention`
- [x] T3 Add the read side of the `audit` module (ports, `Log`, postgres adapter, HTTP handler)
- [x] T4 Add the deletes of `tasks` and `audit`, the `Retention` handler of `execution`, and the protection of the system schedules
- [x] T5 Add `GET /audit` to `api/openapi.yaml`, regenerate, wire the API and the worker, update the README
- [x] T6 Run all checks locally (lint, arch-lint, unit and integration tests, coverage, generated code)
- [x] T7 Check CI
- [x] T8 Update the traceability table and spec status

Definition of done: all ACs green in CI, coverage gate passes, docs updated.
