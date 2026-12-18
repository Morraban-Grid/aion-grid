# 037 — Plan

## Modules and layers touched

The Python worker is a separate program (`workers/python`), not a Go module, so the Go layers are almost untouched.

- `workers/python/aion_worker/` (new, typed package):
  - `sdk.py`: what a handler author uses: `Task`, `Context`, `Result`, `PermanentError`, `Cancelled`, `HandlerRegistry`, the
    decorator `handler(type)` over a default registry.
  - `config.py`: `Settings.load(env)` and `ConfigError`.
  - `log.py`: the JSON formatter (`worker_id`, `task_id`, never payload, result, token or handler error text).
  - `backoff.py`: the waits of ADR-0133 (pure, with an injectable random source).
  - `runner.py`: runs an assignment in the thread pool, builds the `Result`, counts running handlers, keeps the
    `Context` of each task (cancel by task id), truncates error text.
  - `session.py`: one stream: the metadata, the outgoing queue, `Register`/`Registered`, the reader, the heartbeats.
  - `worker.py`: `Worker`: the loop of connections with reconnection, the stop (signals and `Shutdown`), the exit codes.
  - `__main__.py`: `python -m aion_worker` (`--version`, run); imports the modules of `AION_HANDLER_MODULES` (default
    `aion_worker.handlers`, empty until specs 038 and 039).
  - `handlers/__init__.py`: empty package for the next specs.
  - `gen/` (spec 035): untouched, excluded from ruff and mypy.
- `workers/python/tests/`: pytest unit tests, a fake gateway (`grpc` server in a thread) and `support/e2e_handlers.py`
  with the test handlers of the end-to-end test.
- Go: `cmd/aion/python_worker_integration_test.go` (AC-037-14) runs the real gateway role and the Python worker process.
  No change to the Go production code.
- `deploy/docker/python-worker.Dockerfile`, `Makefile`, `.github/workflows/ci.yml`, `.gitignore`, `.env.example`.

## Domain changes (entities, states, errors)

None on the Go side. On the Python side the SDK has `Task` (frozen dataclass), `Context` (the `cancelled` event, `deadline`,
`remaining()`, `raise_if_cancelled()`), `Result(json, refs)`, and the errors `PermanentError`, `Cancelled`.

## Ports (new/changed interfaces)

None in Go. In Python the handler is `Callable[[Task, Context], Result | dict | list | None]`; a plain JSON value is
accepted and wrapped.

## Application

- Start: `Settings.load` → import handler modules → at least one handler → loop: connect, serve until the stream ends,
  wait the backoff, connect again (ADR-0133).
- One session: open `Connect(iterator)` with `authorization: Bearer <token>`; first message `Register`; the first answer has
  to be `Registered` (anything else is a protocol error and a reconnect); then a reader loop and a heartbeat thread
  (every `heartbeat_interval_seconds`, `running` = handlers that run now).
- `Assignment`: ignore a task id that already runs; answer `PERMANENT_ERROR` for a type without handler and
  `RETRYABLE_ERROR` when all slots are busy; otherwise submit to the pool. The handler thread builds the `Context`,
  calls the handler and puts one `Result` in the outgoing queue.
- `Result` mapping: return value → `SUCCESS` (`result_json` = the JSON, `result_refs` = `Result.refs`); `PermanentError` →
  `PERMANENT_ERROR`; `Cancelled` → `CANCELLED`; other exception → `RETRYABLE_ERROR`; a value that is not JSON →
  `PERMANENT_ERROR`. Error text: valid UTF-8, no NUL, 4 KiB.
- `Cancel`: set the event of that task. `Shutdown{grace}`: start the stop with the smaller grace.
- Stop (SIGTERM, SIGINT or `Shutdown`): send `Draining`, wait for the handlers until the grace time, set the event of the ones
  left, wait up to 2 s more for their `Result`, close the stream, exit 0. A second signal exits at once with 1.
- Stream broken: set every event, drop the pending results, reconnect.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

No new route, query or key. The messages are those of spec 035, read and written through the generated code. The queue
that feeds the request iterator is a `queue.Queue` with `None` as the end marker.

## Data changes (migrations)

None.

## API / contract changes (openapi.yaml, proto)

None. The worker follows `proto/aion/worker/v1/worker.proto` as it is.

## Configuration

| Variable | Default | Meaning |
|---|---|---|
| `AION_GATEWAY_ADDR` | `127.0.0.1:50061` | where the gateway listens (ADR-0130) |
| `AION_GATEWAY_TOKEN` | none, required | the token of ADR-0129 |
| `AION_WORKER_ID` | a new UUID | the id of the worker, the same after a reconnection |
| `AION_WORKER_CONCURRENCY` | 4 | handlers at once (at least 1) |
| `AION_SHUTDOWN_GRACE` | 30s | time to finish on a stop |
| `AION_LOG_LEVEL` | info | debug, info, warn or error |
| `AION_HANDLER_MODULES` | `aion_worker.handlers` | modules to import, comma separated; they register handlers |

Durations accept `30s`, `2m`, `500ms`.

## Dependencies added (exact versions, license)

Runtime (`uv.lock` has the transitive ones): `grpcio==1.86.1` (Apache-2.0), `protobuf==7.37.0` (BSD-3-Clause).
Development: `ruff==0.17.8` (MIT), `mypy==2.5.0` (MIT), `pytest==9.2.0` (MIT), `pytest-cov==7.1.0` (MIT), `pytest-timeout==2.4.0` (MIT), `hatchling==1.33.0` (MIT, the build backend),
`types-protobuf==7.36.2.20261217` (Apache-2.0), `types-grpcio==1.86.1.20261217` (Apache-2.0).
Tools: `uv==0.14.0` (MIT/Apache-2.0, installed with pip in `bin/uvenv`); Python 3.14 (PSF) from uv; image base
`python:3.14.11-slim-trixie` pinned by digest (written in the Dockerfile). The generated code needs `protobuf>=7.35.1` and
`grpcio>=1.86.1`, which these versions satisfy. No Go dependency changes.

## Observability (metrics, logs, spans)

Logs only (metrics and traces are phase 6): `worker starting`, `connected`, `registered`, `assignment started`,
`assignment finished` (outcome), `cancel received`, `draining`, `stream lost` (waiting n s), `stopped`. Fields: `worker_id`,
`task_id`, `type`, `attempt`, `outcome`. Never the payload, the result, the token or the error text.

## Test strategy (unit / integration / contract / e2e)

- Unit (pytest, no network except a local gRPC server in a thread): `Settings`, the registry and its errors, the backoff,
  the `Result` mapping, the truncation, the context and the deadline, the logs; and the whole worker against a fake
  gateway (`tests/fake_gateway.py`): token, `Register`, heartbeats while busy, assignment, limits, cancel, deadline, stop
  with and without grace, `Shutdown`, reconnection, refused token, `Registered` with interval 0.
- Contract: the fake gateway uses the generated servicer, so the worker is checked against the same code as the Go side;
  the golden files of spec 035 stay as they are.
- Integration (Go, tag `integration`): the real `aion gateway`, the real broker and database, and the Python worker as a
  process with `support/e2e_handlers.py` (AC-037-14). `make test-integration` builds the environment first.
- Repository tests (`tests/repo/test_python_worker.py`): the pyproject, the lock file, the Makefile and CI wiring, the
  Dockerfile (pinned, non-root, no build tools in the last stage), the documents (AC-037-01, 13, 15). Building the image
  and running `--version` in it is part of `make images` and of the CI job `image`.
- Coverage: `pytest --cov=aion_worker --cov-fail-under=80` with `gen` omitted.

## Risks and mitigations

- A handler that ignores the cancel holds a thread: documented, and the timeout of the task protects the system (ADR-0131).
- The first `make lint` downloads uv, Python 3.14 and the packages: the error message of the targets says it, and CI
  caches nothing, as the Go jobs.
- The Docker build needs the lock file to be exact: `uv sync --frozen`; `make lint-python` runs `uv lock --check`.
- Threads and gRPC streams are easy to deadlock: one writer (the request iterator), one reader, one heartbeat thread, and
  the handlers only touch a thread-safe queue; the tests run with short intervals and a timeout in every wait.
- The end-to-end test needs the Python environment in the `test-integration` job: `make test-integration` depends on
  `python-env`, so a missing environment is a failure, never a skip.
