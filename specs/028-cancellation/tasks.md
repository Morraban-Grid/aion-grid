# 028 — Tasks

- [x] T1 Write failing tests for AC-028-01 to AC-028-14
- [x] T2 Add migration 00003 (`tasks.cancel_requested_at`), the domain request, the outbox kind and the ports
- [x] T3 Add `app.Canceller`, the `cancel` events in the dispatcher, and the rules of `Attempts.begin` and `finish`
- [x] T4 Add `Broker.Cancel`, the cancel signal of the Asynq server and the runner
- [x] T5 Add `POST /tasks/{id}/cancel` to `api/openapi.yaml`, regenerate, add the handler and the scope table; update the README
- [x] T6 Run all checks locally (lint, arch-lint, unit and integration tests, coverage, generated code)
- [x] T7 Check CI
- [x] T8 Update the traceability table and spec status

Definition of done: all ACs green in CI, coverage gate passes, docs updated.
