# 020 — SeaweedFS ObjectStorage adapter
Status: In progress
Phase: 2 · Requirements: FR-009 · ADRs: ADR-0023, ADR-0103

## Context and goal

Some tasks read or produce files that do not fit in a payload or a result (the PDF of `report.pdf`,
spec 023). Those files live in SeaweedFS and the task carries a reference to each one. This feature
lets the code of a handler store, read and delete the files of a task.

## Scope

In scope:

- An `ObjectStorage` port in the `execution` module with store, read and delete.
- Its adapter on the S3 API of SeaweedFS, in the bucket `aion-files`.
- References of the form `s3://<bucket>/<task_id>/<name>`.
- The settings of the connection, and integration tests with a real SeaweedFS.

Out of scope:

- Downloads for clients, through links or through the API (ADR-0103).
- Any handler that uses the storage, and its wiring in a role (spec 023).
- Creating the bucket, access rules per client, and deleting old files (retention).

## User stories

- As the author of a handler, I want to save a file of my task and get its reference, so that I can
  put it in the result.

## Acceptance criteria

- AC-020-01 — Given a task id, a name and a content, when the file is stored, then its reference is `s3://<bucket>/<task_id>/<name>` and reading that reference gives the same bytes and content type.
- AC-020-02 — Given a file that already exists, when it is stored again, then the new content replaces it and the reference is the same.
- AC-020-03 — Given a name that is empty, longer than 255 characters, `.`, `..` or with characters other than letters, digits, `.`, `_` and `-`, then storing is refused as invalid input and nothing is written.
- AC-020-04 — Given a content larger than `AION_MAX_FILE` (32 MiB), then storing is refused as invalid input and no file is left.
- AC-020-05 — Given a reference to a file that does not exist, then reading it gives a not found error; deleting it is not an error.
- AC-020-06 — Given a stored file, when it is deleted, then reading it gives a not found error.
- AC-020-07 — Given a reference that is malformed, of another bucket or with an invalid name, then reading and deleting are refused as invalid input without calling the storage.
- AC-020-08 — Given the storage cannot be reached, refuses the credentials or has no bucket, then every operation gives an unavailable error whose message has no address and no secret.
- AC-020-09 — Given missing or wrong settings (`AION_S3_ENDPOINT`, `AION_S3_ACCESS_KEY`, `AION_S3_SECRET_KEY`), then building the storage fails with an error that names each variable and shows no secret.

## Edge cases and errors

- An empty file is valid.
- The content is passed as a stream; a file is not required to fit twice in memory.
- A context that ends cancels the operation.

## Non-functional notes

- Secrets and file contents are never logged.
- `AION_S3_BUCKET` is `aion-files` by default. No role needs these settings yet.

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-020-01 | FR-009 | `TestAC_020_01_02_04_05_06_Files`, `TestAC_020_07_References` |
| AC-020-02 | FR-009 | `TestAC_020_01_02_04_05_06_Files` |
| AC-020-03 | FR-009 | `TestAC_020_03_Names`, `TestAC_020_07_RefusedWithoutCallingTheStorage` |
| AC-020-04 | FR-009 | `TestAC_020_01_02_04_05_06_Files`, `TestAC_020_07_RefusedWithoutCallingTheStorage` |
| AC-020-05 | FR-009 | `TestAC_020_01_02_04_05_06_Files` |
| AC-020-06 | FR-009 | `TestAC_020_01_02_04_05_06_Files` |
| AC-020-07 | FR-009 | `TestAC_020_07_References`, `TestAC_020_07_RefusedWithoutCallingTheStorage` |
| AC-020-08 | FR-009 | `TestAC_020_08_Unavailable` |
| AC-020-09 | FR-009 | `TestAC_020_09_Storage` |

## Open questions
- None.
