# 033 — Tasks

- [ ] T1 Write failing tests for AC-033-01 to AC-033-13
- [ ] T2 Add the domain (`QueueStats`, `ParseQueue`, `WorkerFilter`), the ports, the scopes and the `ListWorkers` query
- [ ] T3 Add the `Queues` and `Workers` use cases of `execution`, the Asynq `Control` and the Postgres worker list
- [ ] T4 Add the four operations to `api/openapi.yaml`, regenerate, add the HTTP handler, wire the API, update README and ARCHITECTURE
- [ ] T5 Run all checks locally (lint, arch-lint, unit and integration tests, coverage, generated code)
- [ ] T6 Check CI
- [ ] T7 Update the traceability table and spec status

Definition of done: all ACs green in CI, coverage gate passes, docs updated.
