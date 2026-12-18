# 037 — Tasks

- [x] T1 Write failing tests for AC-037-01 to AC-037-15 (pytest, the fake gateway, the Go end-to-end test, repository tests)
- [x] T2 Create the uv project, the Makefile targets (`python-tools`, `python-env`, `lint-python`, `test-python`) and the CI job
- [x] T3 Add the SDK (`sdk.py`, `config.py`, `log.py`, `backoff.py`)
- [x] T4 Add the runner, the session and the worker with reconnection and the stop (`runner.py`, `session.py`, `worker.py`, `__main__.py`)
- [x] T5 Add `python-worker.Dockerfile` and build it in `make images`
- [x] T6 Update README, `docs/ARCHITECTURE.md`, `docs/SPEC.md`, `.env.example`
- [x] T7 Run all checks locally (lint, arch-lint, Go and Python tests, integration, images)
- [ ] T8 Check CI
- [ ] T9 Update the traceability table and spec status

Definition of done: all ACs green in CI, coverage gate passes, docs updated.
