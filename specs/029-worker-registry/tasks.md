# 029 — Tasks

- [ ] T1 Write failing tests for AC-029-01 to AC-029-12
- [ ] T2 Add the domain (`Worker`, `LostBefore`), the port, the SQL queries and the postgres methods
- [ ] T3 Add `Presence`, `LostDetector` and the running counter of the `Runner`
- [ ] T4 Add `AION_WORKER_RETENTION`; wire the worker role and the scheduler loop; update `.env.example`, the settings table and the README
- [ ] T5 Run all checks locally (lint, arch-lint, unit and integration tests, coverage, generated code)
- [ ] T6 Check CI
- [ ] T7 Update the traceability table and spec status

Definition of done: all ACs green in CI, coverage gate passes, docs updated.
