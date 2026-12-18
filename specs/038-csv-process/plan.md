# 038 — Plan

## Modules and layers touched

- Go, `internal/tasks`: `domain/csv.go` declares `CSVProcess(defaultMaxRetries)` (runtime `python`, 5 min, maximum 30 min,
  JSON Schema); `module.go` adds it to the registry. No other Go production code changes: the dispatcher already publishes
  to `py.<priority>` and the gateway already takes those queues.
- Python, `workers/python/aion_worker/`:
  - `sdk.py`: `HandlerRegistry.on_start(hook)`: a module of handlers says what it needs from the environment.
  - `__main__.py`: runs those hooks after the imports; a `ConfigError` ends with exit code 2.
  - `config.py`: `StorageSettings.load(env)` (`AION_S3_*`, `AION_MAX_FILE`).
  - `storage.py` (new): `ObjectStore` over `minio`: `download(reference, path)`, `put(task_id, name, content_type, path)`.
  - `handlers/__init__.py`: imports `csv_process`.
  - `handlers/csv_process/` (new): `spec.py` (checks of the payload), `rows.py` (reading and typing), `aggregate.py`,
    `handler.py` (the flow and the registration).
- Tests: `workers/python/tests/`, `cmd/aion/csv_process_integration_test.go`, `tests/repo/test_csv_process.py`.
- Docs: README, `docs/ARCHITECTURE.md` §8.4, `docs/SPEC.md`, `.env.example`.

## Domain changes (entities, states, errors)

One new task type; no state or error is new. In Python: `CsvSpec` (the checked payload), `Column`, `Aggregation`.

## Ports (new/changed interfaces)

None in Go. In Python the handler depends on a protocol `Store` (`download`, `put`), so its tests use a fake.

## Application

1. Check the payload (ADR-0134) → `PermanentError` naming the field.
2. Download `input` to a temporary folder: another bucket, a missing object or a size above `AION_MAX_FILE` is permanent;
   any other failure of the storage is retryable.
3. Read with `csv.reader` (`utf-8-sig`, `errors="surrogateescape"` so that a bad byte marks only its row). The number of a
   line in messages is the one where its record starts.
4. Type each row; apply `on_invalid`; accumulate groups, or write the valid rows straight to the output file.
5. Check `context.raise_if_cancelled()` every 1000 rows and before the upload.
6. Upload `result.csv`; return `Result` with the summary and the reference.

Numbers: `int` is `[+-]?digits`, `float` is a decimal with an optional exponent and has to be finite; a `sum` of
integers outside 64 bits, or a float aggregate that is not finite, is permanent. Dates use `date.fromisoformat` after a
`YYYY-MM-DD` check. Groups sort by their typed values, null first.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

No new route, query, key or message. S3: `stat_object`, `get_object`, `put_object`; path style, region `us-east-1`,
as the Go adapter does.

## Data changes (migrations)

None.

## Error handling and idempotency

The output name is fixed, so a second attempt replaces the file. A task id comes from the gateway and is checked to be a
UUID before it is used in a key. The messages never carry a value, a key or a payload.

## Observability (logs, metrics, spans)

The handler logs `task_id` and the counts of rows and groups.

## Test strategy

| AC | Tests |
|---|---|
| 01, 02 | Go unit tests of `tasks/domain` and of the registry with the schema |
| 03, 05–09 | pytest of `spec.py`, `rows.py`, `aggregate.py` and the handler with a fake store |
| 04, 10, 12 | pytest of `storage.py` (fake client), `config.py` and `__main__.py` |
| 11, 14 | pytest of the handler: cancel while reading, captured logs |
| 13 | Go integration: API, scheduler, relay, gateway, a real Python worker and SeaweedFS |
| 15 | `tests/repo/test_csv_process.py` |

Changes to existing tests: the default modules now register a handler, so the tests of spec 037 that expect "no handlers"
name a module without handlers.

## New dependencies (pinned versions and license)

- `minio==7.2.20` (Apache-2.0), runtime, in `workers/python/pyproject.toml`; its dependencies are locked in `uv.lock`.

No new Go dependency.

## Risks

- `minio` has to install on Python 3.14 (it depends on packages with compiled parts); checked first, in T2.
- One more SeaweedFS container makes the integration run longer and can add to the Docker timeouts.
