# ADR-0133 — The Python worker reconnects with the same id
Status: Accepted
Date: 2026-12-18
## Context
The stream with the gateway can break (a restart of the gateway, the network). Restarting the whole Python process is
slow and loses the other tasks of the worker, and the gateway already treats a broken stream as a lost worker (ADR-0129).
## Decision
The worker keeps one `worker_id` for the life of the process (`AION_WORKER_ID` or a new UUID) and, when the stream
breaks, it cancels its running handlers locally (the gateway has already ended their attempts as `lost`), and connects
again without limit. The wait before each try is 1 s, 2 s, 4 s and so on up to 30 s, with full jitter, and goes back to
1 s after a stream that stayed up. A refused token (`UNAUTHENTICATED`) or a refused registration (`INVALID_ARGUMENT`)
ends the process with exit code 1, because trying again cannot fix them. A new session with the same id replaces the old
one in the gateway, so a worker that reconnects before the gateway noticed does not duplicate.
## Alternatives considered
Exit and let Kubernetes restart the pod (slow, and each cut loses all the slots).
## Consequences
The results of the handlers that were running when the stream broke are dropped, and the tasks go back to the queue.
