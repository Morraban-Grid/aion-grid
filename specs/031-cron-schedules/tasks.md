# 031 — Tasks

- [ ] T1 Write failing tests for AC-031-01 to AC-031-16
- [ ] T2 Add the migration, the scopes, the setting `AION_CRON_POLL` and the dependency
- [ ] T3 Add the domain, the ports, the SQL queries and the adapters of `scheduling` (postgres, cron, lock)
- [ ] T4 Add `Schedules` and `Ticker`, and the `Submitter` of the `tasks` module
- [ ] T5 Add the endpoints to `api/openapi.yaml`, regenerate, add the handler and the scope table; wire the API and the scheduler; update the README
- [ ] T6 Run all checks locally (lint, arch-lint, unit and integration tests, coverage, generated code)
- [ ] T7 Check CI
- [ ] T8 Update the traceability table and spec status

Definition of done: all ACs green in CI, coverage gate passes, docs updated.
