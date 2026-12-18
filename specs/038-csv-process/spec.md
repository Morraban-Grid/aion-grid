# 038 — Handler `csv.process` (Python)
Status: In progress
Phase: 4 · Requirements: FR-009, FR-010, FR-011, FR-018, FR-020, FR-021, FR-026 · ADRs: ADR-0134, ADR-0135

## Context and goal

The Python worker of spec 037 runs handlers but has none for a real task type. This feature adds the first one,
`csv.process`: it reads a CSV that is already stored in SeaweedFS, checks its columns, aggregates it with `group_by`
and stores the result as a CSV file, with a JSON summary as the result of the task. It also declares the task type in
the registry of the API (runtime `python`), so that a client can submit it and the task goes to the `py.*` queues and to
the Python worker through the gateway. The rules of the payload and of the processing are those of ADR-0134, and the
access to the objects is that of ADR-0135.

## Scope

In scope:

- The task type `csv.process` in the Go registry (name, runtime `python`, JSON Schema, default priority, default timeout
  5 min, maximum 30 min, default retries from `AION_DEFAULT_MAX_RETRIES`), listed by `GET /api/v1/task-types`.
- In `workers/python`: the handler, the checks of the payload, the CSV reading, the typing, the aggregations, the result
  file and summary, the cancellation, and the class `ObjectStore` with the `minio` client and its settings.
- The registration of the handler when the worker starts (`aion_worker.handlers`).
- An end-to-end test with the real gateway, a Python worker and SeaweedFS, and the documentation.

Out of scope:

- Uploading the input file or downloading the result (ADR-0103: a later spec).
- `image.resize` (spec 039) and operations other than the ones of ADR-0134.
- The dashboard form for this type and the e2e of phase 5.

## User stories

- As a client, I want to submit a CSV that I stored with a description of its columns and get a validated and aggregated
  CSV and a summary, so that I do not write that code.
- As an operator, I want a bad row to be a clear permanent failure (or to be skipped when the client says so), and a
  storage that is down to be retried, so that retries only happen when they can help.
- As a developer, I want the handler to be an example of how to write one with the SDK.

## Acceptance criteria

- AC-038-01 — Given the registry of the API, then `csv.process` is a type of runtime `python` with a schema, the
  default priority `default`, a default timeout of 5 min, a maximum of 30 min and the default retries; `GET
  /api/v1/task-types` lists it; a task of this type goes to the queue `py.<priority>`.
- AC-038-02 — Given the schema, then it rejects, with a 422 that names the field, a payload with an unknown property, a
  missing `input` or `columns`, an `input` that does not start with `s3://`, a type or `op` or `on_invalid` that is not
  in the lists, a `count` with a column, a `sum` without one, more than 50 columns, 3 group columns or 20 aggregations,
  and accepts a payload that is valid.
- AC-038-03 — Given a payload, then the Python handler checks it with the same rules (the names of the columns are
  unique, `group_by` and `column` name declared columns, the type of the column fits the operation, the names `as` are
  unique and not group columns), and a payload that fails is a `PermanentError` that names the field and never a value.
- AC-038-04 — Given `input`, then the handler opens the object only in the bucket of `AION_S3_BUCKET`; another bucket, a
  missing object or an object bigger than `AION_MAX_FILE` is a permanent failure; a storage that does not answer or
  fails is a retryable one; the object is read in streaming through a temporary file, never whole in memory.
- AC-038-05 — Given the file, then the first line is the header with the delimiter of the payload (a BOM is ignored,
  quotes follow RFC 4180); a declared column that is not in the header, a name repeated in the header or an empty file
  is a permanent failure; the undeclared columns are ignored.
- AC-038-06 — Given the rows, then a required value that is empty, a value that is not of its type (`int`, `float` without
  `nan` and `inf`, `date` as `YYYY-MM-DD`) or a row with fewer fields than the header is invalid; an empty optional value
  is null.
- AC-038-07 — Given `on_invalid` `fail` (the default), then the first invalid row is a permanent failure whose message has
  the line number and the column and never the value; given `skip`, the invalid rows are left out, counted, and the
  first 100 line numbers are in the summary.
- AC-038-08 — Given `aggregations`, then `count`, `sum`, `min`, `max` and `avg` work over the valid rows with null values
  left out (`count` counts rows), with and without `group_by`; the output has one row per group sorted by the group
  columns, or one row without `group_by`; an integer `sum`, `min` and `max` stay integers, `avg` is a float; more than
  100 000 groups is a permanent failure.
- AC-038-09 — Given no `aggregations`, then the output has the valid rows with the declared columns, in the order of
  `columns`.
- AC-038-10 — Given the output, then it is stored as `s3://<bucket>/<task_id>/result.csv` with the content type
  `text/csv`, the same name in every attempt, and the result of the task is the JSON of ADR-0134 with `refs` having that
  reference; the JSON has at most 64 KiB.
- AC-038-11 — Given a `Cancel`, a stop or a lost stream while a file is being read, then the handler stops within 1000
  rows by `context.raise_if_cancelled()`, stores nothing and the task ends as the SDK says (`cancelled`).
- AC-038-12 — Given the worker, then it registers `csv.process` at start through `aion_worker.handlers`; the settings
  `AION_S3_ENDPOINT`, `AION_S3_ACCESS_KEY` and `AION_S3_SECRET_KEY` are required and `AION_S3_BUCKET` and
  `AION_MAX_FILE` have defaults; a wrong or missing one ends the worker with exit code 2 that names the variable and
  never its value.
- AC-038-13 — Given the real gateway, a Python worker with `csv.process` and SeaweedFS, when a task with a stored CSV is
  submitted, then it ends `succeeded` with the summary, the file `result.csv` has the aggregates, a bad row ends the
  task `failed` with a message without values, and a missing object ends it `failed` too.
- AC-038-14 — Given the logs of the handler, then they have the task id and the counts and never a value of the file, the
  payload or the object key.
- AC-038-15 — Given the README, `docs/ARCHITECTURE.md`, `docs/SPEC.md` and `.env.example`, then they describe the task
  type, its payload with an example, the result and the settings of the Python worker for the storage.

## Edge cases and errors

- A file with only the header: zero rows read, an output with the header (and, with aggregations without `group_by`, one
  row with `count` 0 and null for the others, written as empty).
- A value with the delimiter or a line break inside quotes is one value.
- `sum` of integers that does not fit in 64 bits is a permanent failure (the result could not be stored as JSON).
- Two attempts of the same task write the same object; a task whose first attempt stored the file and failed later leaves
  the file of the last attempt.
- A line longer than the limit of the `csv` module (128 KiB per field) is an invalid row.
- Decoding: the file is UTF-8; a byte that is not valid is an invalid row of that line.

## Non-functional notes

- Memory does not grow with the rows, only with the groups (at most 100 000) and with the line that is read.
- The handler does not log values, keys or payloads (NFR); the errors name lines and columns.
- Dependencies: only `minio` is new (ADR-0135); the CSV, the dates and the numbers use the standard library.

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-038-01 | FR-010, FR-011 | `TestAC_038_01_Declaration`, `TestAC_011_01_ListTaskTypes`, `TestAC_026_06_07_TimeoutsOfTheRegisteredTypes` |
| AC-038-02 | FR-010 | `TestAC_038_02_Payload` |
| AC-038-03 | FR-010 | `test_ac_038_03_*` (`tests/test_csv_process.py`) |
| AC-038-04 | FR-009 | `test_ac_038_04_*` (`tests/test_storage.py`) |
| AC-038-05 | FR-018 | `test_ac_038_05_*` |
| AC-038-06 | FR-018 | `test_ac_038_06_*` |
| AC-038-07 | FR-020, FR-021 | `test_ac_038_07_*` |
| AC-038-08 | FR-018 | `test_ac_038_08_*` |
| AC-038-09 | FR-018 | `test_ac_038_09_without_aggregations_the_valid_rows_have_the_declared_columns` |
| AC-038-10 | FR-009 | `test_ac_038_10_*` (`tests/test_storage.py`), the checks of every run in `tests/test_csv_process.py`, `TestAC_038_13_*` |
| AC-038-11 | FR-026 | `test_ac_038_11_a_cancel_stops_the_reading_and_stores_nothing` |
| AC-038-12 | FR-018 | `test_ac_038_12_*` (`tests/test_storage.py`, `tests/test_csv_process.py`, `tests/test_main.py`) |
| AC-038-13 | FR-018 | `TestAC_038_13_ACSVIsProcessedFromTheAPIToTheStorage` (Go integration) |
| AC-038-14 | NFR | `test_ac_038_14_the_log_has_counts_and_no_values`, `TestAC_038_13_*` |
| AC-038-15 | FR-018 | `test_ac_038_15_the_documents_describe_the_task_type` |

## Open questions
- None.
