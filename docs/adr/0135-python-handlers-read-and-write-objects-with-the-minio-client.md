# ADR-0135 — Python handlers read and write objects with the minio client
Status: Accepted
Date: 2026-12-18
## Context
The Python handlers (`csv.process`, `image.resize`) read an object of SeaweedFS and store another one. The Go adapter uses
`minio-go` and the settings `AION_S3_*` (spec 020, ADR-0103).
## Decision
The Python worker uses the package `minio` (the Python client of the same project, Apache-2.0, a small dependency) behind
a small class `ObjectStore` with `open(reference)` and `put(task_id, name, content_type, path)`. The settings are the
ones of the Go worker: `AION_S3_ENDPOINT`, `AION_S3_ACCESS_KEY`, `AION_S3_SECRET_KEY`, `AION_S3_BUCKET` (default
`aion-files`) and `AION_MAX_FILE` (default 32MiB). A handler reads an object by its reference and only in the configured
bucket, no bigger than `AION_MAX_FILE`, and writes `s3://<bucket>/<task_id>/<name>`, as the Go handlers do, so a repeated
attempt replaces the file. A missing object or a reference of another bucket is a permanent failure; a storage that does
not answer is a retryable one. The files go through a temporary folder of the worker, never into memory whole.
## Alternatives considered
`boto3` (a much bigger dependency); a hand-written S3 client (signing is easy to get wrong).
## Consequences
The Python image needs the S3 settings, and a worker whose handlers need them refuses to start without them (exit code 2).
