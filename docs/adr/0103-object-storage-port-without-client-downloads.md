# ADR-0103 — The object storage port stores files for handlers, not downloads for clients
Status: Accepted
Date: 2026-12-10
## Context
Spec 020 adds the adapter of SeaweedFS (ADR-0023). Results carry references such as
`s3://aion-files/<task_id>/<name>`, and the design does not say how a client downloads a file.
## Decision
- The port of the `execution` module stores, reads and deletes the files of a task, for the code that
  runs inside Aion.
- Client downloads are decided in a later spec: neither temporary links nor an API route here.
## Alternatives considered
Presigned links in the adapter; a download route in the API that checks permissions.
## Consequences
Until that spec a client sees the reference of a file but cannot download it through Aion.
