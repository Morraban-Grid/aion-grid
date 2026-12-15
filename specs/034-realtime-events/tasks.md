# 034 — Tasks

- [x] T1 Write failing tests for AC-034-01 to AC-034-15
- [x] T2 Add the `platform` domain (`Event`) and ports, the scope `events:read` and `database.AfterCommit`
- [x] T3 Add the `Events` and `Hub` use cases and the Redis publisher and subscriber
- [x] T4 Add `GET /events` to `api/openapi.yaml`, regenerate, add the SSE handler and the three settings
- [x] T5 Add the glue of `cmd/aion` (audit decorator, worker registry decorator, queue poller), wire the API and scheduler roles and the shutdown of the streams
- [x] T6 Update README, `docs/ARCHITECTURE.md`, `api/schemathesis.toml` and the contract test
- [x] T7 Run all checks locally (lint, arch-lint, unit and integration tests, coverage, generated code)
- [ ] T8 Check CI
- [ ] T9 Update the traceability table and spec status

Definition of done: all ACs green in CI, coverage gate passes, docs updated.
