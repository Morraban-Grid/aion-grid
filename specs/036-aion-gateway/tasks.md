# 036 — Tasks

- [x] T1 Write failing tests for AC-036-01 to AC-036-18
- [x] T2 Add the domain pieces (`EndLost`, `ErrWorkerLost`, `Delivery.WorkerID`, `ChooseWorker`) and the `HandlerSet` port, and change the runner and `tasks` for them
- [x] T3 Add the `Gateway` pool, the remote handler, the processor and the presence of the Python workers
- [x] T4 Add the gRPC server (token, sessions, translation of messages) and the three settings
- [x] T5 Add the role `aion gateway` to `cmd/aion` (gRPC, Asynq of `py.*`, graceful stop), `.env` and `run.sh`
- [x] T6 Update README, `docs/ARCHITECTURE.md`, `docs/SPEC.md` and `.env.example`
- [x] T7 Run all checks locally (lint, arch-lint, unit and integration tests, coverage, generated code)
- [ ] T8 Check CI
- [ ] T9 Update the traceability table and spec status

Definition of done: all ACs green in CI, coverage gate passes, docs updated.
