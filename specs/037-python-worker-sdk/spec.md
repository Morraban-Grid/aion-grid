# 037 — Python worker SDK and image
Status: In progress
Phase: 4 · Requirements: FR-018, FR-026 (gRPC `Cancel`), FR-028, FR-029, FR-030 · ADRs: ADR-0131, ADR-0132, ADR-0133

## Context and goal

The gateway of spec 036 gives the jobs of the `py.*` queues to Python workers over the stream of the contract of spec
035. Until now the other end of that stream was a Go test client. This feature builds the real one: the package
`aion_worker`, an SDK that a Python developer uses to write handlers, and the command that runs a worker with them. It
connects to the gateway with a token, registers its task types, sends heartbeats, runs the handlers in threads, answers
`Cancel` and `Shutdown`, reconnects when the stream breaks, and stops gracefully. It also builds the image of the worker.
The handlers of the real task types are the next two specs (038, 039); here only test handlers exist.

## Scope

In scope:

- The uv project `workers/python` (ADR-0132): `pyproject.toml`, `uv.lock`, the package `aion_worker`, ruff, mypy strict,
  pytest with a coverage gate, `make lint-python` and `make test-python`, and a CI job.
- The SDK: registering handlers, the types that a handler receives and returns, the errors that say retryable,
  permanent and cancelled, and the cooperative cancellation (ADR-0131).
- The worker: settings from the environment, the stream with the gateway, `Register`, heartbeats, `Assignment`,
  `Result`, `Cancel`, `Draining`, `Shutdown`, the stop on SIGTERM and SIGINT, and the reconnection (ADR-0133).
- JSON logs with the worker id and the task id.
- The image `deploy/docker/python-worker.Dockerfile`, built by `make images`.
- An end-to-end test with the real gateway and a real Python worker, and the documentation.

Out of scope:

- The handlers `csv.process` and `image.resize` (specs 038, 039) and registering their task types in the API.
- Sending `Progress` (the gateway ignores it, spec 036), TLS and mTLS, metrics and traces, the manifests of Kubernetes.

## User stories

- As a developer of a Python handler, I want to write a function and register it with a name, so that I do not touch
  gRPC.
- As an operator, I want a Python worker to survive a restart of the gateway and to stop without losing tasks, as the Go
  worker does.
- As a developer, I want one command and one image that run the worker with the handlers that I installed.

## Acceptance criteria

- AC-037-01 — Given `workers/python`, then it is a uv project with a lock file for Python 3.14, the package
  `aion_worker` has typed code (`py.typed`), and `make lint-python` runs ruff (check and format), mypy strict and
  `make test-python` runs pytest with a coverage gate of 80% that excludes the generated code; the CI job `lint-python`
  runs both.
- AC-037-02 — Given the environment, when the worker starts, then it reads `AION_GATEWAY_ADDR` (default
  `127.0.0.1:50061`), `AION_GATEWAY_TOKEN` (required), `AION_WORKER_ID` (a UUID; default a new one),
  `AION_WORKER_CONCURRENCY` (default 4, at least 1), `AION_SHUTDOWN_GRACE` (default 30 s) and `AION_LOG_LEVEL`; a wrong
  or missing value ends the process with exit code 2 and a message that names the variable and never its value.
- AC-037-03 — Given the SDK, when a handler is registered with `@handler("type")` (or `Worker.register`), then it is a
  function `(Task, Context) -> Result | None`; registering the same type twice, an empty type or a handler that is not
  callable raises an error at once; `Task` has `id`, `type`, `payload` (parsed JSON), `attempt`, `deadline` and
  `trace_context`.
- AC-037-04 — Given handlers and a reachable gateway, when the worker starts, then it opens the stream with the
  metadata `authorization: Bearer <token>`, sends `Register` with the registered types, the concurrency and its
  version, waits for `Registered`, and uses the heartbeat interval that the gateway answers; a worker with no handlers
  ends with exit code 2.
- AC-037-05 — Given a registered worker, then it sends `Heartbeat{worker_id, running}` every interval with the number of
  handlers that run now, also while all its slots are busy.
- AC-037-06 — Given an `Assignment`, when a slot is free, then the handler of its type runs in a thread with the task
  and a `Context`; the worker never runs more than `concurrency` handlers at once, and an assignment above the limit or
  of a type without handler is answered at once with `RETRYABLE_ERROR` or `PERMANENT_ERROR` respectively.
- AC-037-07 — Given a handler that ends, then the worker sends one `Result`: `SUCCESS` with the JSON that it returned
  (and the refs), `PERMANENT_ERROR` when it raised `PermanentError`, `CANCELLED` when it raised `Cancelled`, and
  `RETRYABLE_ERROR` for any other exception; the error text is kept to 4 KiB of valid UTF-8, and a result that is not
  JSON is a `PERMANENT_ERROR`.
- AC-037-08 — Given a `Cancel` for a running task, then `context.cancelled` is set and `context.raise_if_cancelled()`
  raises `Cancelled`; a `Cancel` for a task that does not run is ignored; a handler that ignores the event is not killed.
- AC-037-09 — Given the `deadline` of an assignment, then `context.deadline` and `context.remaining()` tell the time
  that is left, and the SDK does not stop the handler by itself when it passes (the gateway sends `Cancel`).
- AC-037-10 — Given SIGTERM or SIGINT or a `Shutdown{grace_seconds}`, then the worker sends `Draining`, runs the handlers
  that it has until they end or the grace time ends (the smaller of the signal grace and the one of the message), sets
  `context.cancelled` of the ones left, closes the stream and exits with code 0 within the grace time.
- AC-037-11 — Given a broken stream, then the worker sets `context.cancelled` of its handlers, drops their results, and
  connects again with the same `worker_id` with the waits of ADR-0133; `UNAUTHENTICATED` and `INVALID_ARGUMENT` end the
  process with exit code 1.
- AC-037-12 — Given the logs, then they are JSON lines with `worker_id` and, when they apply, `task_id`, and never the
  payload, the result, the token or the error text of a handler.
- AC-037-13 — Given `make images`, then it also builds the image of the worker from `python-worker.Dockerfile`: a pinned
  base, dependencies from the lock file, a non-root user, no build tools in the final stage, and
  `python -m aion_worker --version` answers inside it.
- AC-037-14 — Given the real gateway, a Python worker with test handlers and a task of its type, when the task runs, then
  the task ends `succeeded` with the result, a retryable and a permanent failure behave as for Go, a cancel ends
  `cancelled`, the stop of the worker ends with code 0, and the worker row is `python`, `active` and then `stopped`.
- AC-037-15 — Given the README, `docs/ARCHITECTURE.md` (§8.4 and the layout of `workers/python`), `.env.example` and
  `docs/SPEC.md` §12, then they describe the worker, its settings and how to write a handler.

## Edge cases and errors

- A gateway that is not up yet: the first connection also retries with the same waits.
- A `Registered` with `heartbeat_interval_seconds` of 0 or less is a protocol error: the worker uses 10 s and logs it.
- A message of the gateway that the worker does not know is ignored (the contract may grow, ADR-0126).
- Two `Assignment` for the same task id at once: the second one is ignored.
- A handler that returns after the worker started to stop: its `Result` is sent if the stream is still open.
- The payload that is not valid JSON never happens (the API validates it); if it does, the task is a `PERMANENT_ERROR`.

## Non-functional notes

- A handler never blocks the heartbeat or the reading of the stream (separate threads).
- The SDK keeps no task data after the `Result` is sent.
- Python 3.14, the dependencies and the tools are pinned in `uv.lock`; only free software.

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-037-01 | FR-018 | `test_ac_037_01_it_is_a_uv_project_for_python_314_with_a_lock_file`, `test_ac_037_01_make_runs_the_checks_and_ci_has_a_job`; `make lint-python` and `make test-python` in the job `lint-python` |
| AC-037-02 | FR-018 | `test_ac_037_02_*` (`tests/test_config.py`), `test_ac_037_02_a_missing_token_ends_with_code_2_and_names_the_variable` |
| AC-037-03 | FR-018 | `test_ac_037_03_*` (`tests/test_sdk.py`) |
| AC-037-04 | FR-018 | `test_ac_037_04_it_registers_with_the_token_and_what_it_can_do`, `test_ac_037_04_a_worker_with_no_handlers_ends_with_code_2`, `test_ac_037_04_a_heartbeat_interval_that_is_not_positive_becomes_10_seconds`, `test_ac_037_04_a_first_answer_that_is_not_registered_is_a_protocol_error_and_a_new_try`, `test_ac_037_04_the_handler_modules_are_imported_and_no_handler_is_code_2`, `test_ac_037_04_a_module_that_cannot_be_imported_is_code_2` |
| AC-037-05 | FR-029 | `test_ac_037_05_heartbeats_say_how_many_handlers_run_even_when_all_slots_are_busy` |
| AC-037-06 | FR-018 | `test_ac_037_06_*` (`tests/test_runner.py`), `test_ac_037_06_07_an_assignment_runs_and_its_result_comes_back`, `test_messages_that_the_worker_does_not_know_are_ignored` |
| AC-037-07 | FR-018, FR-020, FR-021 | `test_ac_037_07_*` (`tests/test_runner.py`) |
| AC-037-08 | FR-026 | `test_ac_037_08_*` (`tests/test_sdk.py`, `tests/test_runner.py`), `test_ac_037_08_a_cancel_reaches_the_handler` |
| AC-037-09 | FR-023 | `test_ac_037_09_the_context_tells_the_time_that_is_left`, `test_ac_037_09_the_deadline_is_shown_and_does_not_stop_the_handler` |
| AC-037-10 | FR-030, NFR-012 | `test_ac_037_10_*` (`tests/test_worker.py`, `tests/test_runner.py`) |
| AC-037-11 | FR-028 | `test_ac_037_11_*` (`tests/test_worker.py`, `tests/test_backoff.py`, `tests/test_runner.py`) |
| AC-037-12 | NFR | `test_ac_037_12_*` (`tests/test_log.py`, `tests/test_runner.py`, `tests/test_worker.py`) |
| AC-037-13 | FR-018 | `test_ac_037_13_the_image_is_pinned_non_root_and_without_build_tools`, `test_ac_037_13_make_images_builds_both_images`, `test_ac_037_13_version`; the job `image` runs `make images` |
| AC-037-14 | FR-018 | `TestAC_037_14_ARealPythonWorkerRunsTasksOfTheRealGateway` (Go integration) |
| AC-037-15 | FR-018 | `test_ac_037_15_the_documents_describe_the_worker` |

## Open questions
- None.
