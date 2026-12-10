# 020 — Plan

## Modules and layers touched

`execution` (domain, ports, a new adapter `adapters/s3`, `module.go`), `internal/shared/config`,
`.env.example` and `README.md`. No role is wired.

## Domain changes (entities, states, errors)

- `execution/domain`: `File{TaskID, Name, ContentType, Size, Content}`, `Object{ContentType, Size,
  Content}`, and `Reference{Bucket, TaskID, Name}` with its text form, its parser and the rules for
  names. No task state changes.

## Ports (new/changed interfaces)

- `execution/ports.ObjectStorage`:
  - `Put(ctx, File) (reference string, error)`.
  - `Get(ctx, reference string) (Object, error)`; the caller closes the content.
  - `Delete(ctx, reference string) error`.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

`execution/adapters/s3`: the storage on `minio-go`, with path-style requests to the configured
endpoint and at most 3 tries.

- Object key: `<task_id>/<name>`.
- `Put` checks the name, the declared size and the limit before sending anything, and fails while
  sending if the content is shorter or longer than declared, so that no file is left. The content
  type is `application/octet-stream` when none is given; SeaweedFS may then take it from the
  extension of the name. The adapter also checks that the bucket exists: SeaweedFS would create it on a write and
  answers a read in a missing bucket like a missing file.
- `Get` asks for the object before returning, so that a missing file is reported at once.
- A missing key is `not_found`; any other failure of the storage is `unavailable`, with the cause
  kept for the logs and a message without address.

## Data changes (migrations)

None.

## API / contract changes (openapi.yaml, proto)

None.

## Configuration

`config.LoadStorage`: `AION_S3_ENDPOINT` (an http or https URL without path), `AION_S3_ACCESS_KEY`,
`AION_S3_SECRET_KEY`, `AION_S3_BUCKET` (`aion-files`) and `AION_MAX_FILE` (`32MiB`). The first three
have no default.

## Dependencies added (exact versions, license)

- `github.com/minio/minio-go/v7` v7.4.1, Apache-2.0: a small S3 client. It is the client library
  only; the MinIO server stays excluded (ADR-0023).

## Observability (metrics, logs, spans)

None: the adapter returns errors and the caller logs them.

## Test plan (unit / integration / contract / E2E per AC)

| AC | Tests |
|---|---|
| 01, 02, 04, 05, 06 | integration tests with SeaweedFS (`chrislusf/seaweedfs:4.56`, as in `make dev-deps`) |
| 03, 07 | unit tests of the names and references, and of the adapter with an address that answers nothing |
| 08 | integration tests with wrong credentials, a missing bucket and a closed port |
| 09 | unit tests of `LoadStorage` |

## Risks and rollback

- The new library brings several indirect dependencies, which the image scan of CI will check.
- Files of tasks that are never finished stay until the retention work.
- Rollback is reverting the pull request: nothing uses the storage yet.
