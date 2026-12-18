# ADR-0131 — Python handlers run in threads and stop cooperatively
Status: Accepted
Date: 2026-12-18
## Context
The handlers of the Python workers (`csv.process`, `image.resize`) work with files and CPU (csv, Pillow). The SDK has to
run up to `concurrency` of them at once, tell them to stop on `Cancel`, on a timeout or on a stop, and never block the
stream with the gateway.
## Decision
The SDK uses synchronous gRPC and a `ThreadPoolExecutor` with one thread per slot (`concurrency`). A handler is a plain
function `handler(task, context)`. Cancellation is cooperative: `context.cancelled` is a `threading.Event` that the SDK
sets on `Cancel`, on a stop that ran out of grace and on the loss of the stream; `context.raise_if_cancelled()` raises
`Cancelled`. The SDK never kills a thread. A handler that ignores the event keeps its thread until it returns, and the
gateway has already moved on (its late `Result` is ignored, ADR-0128).
## Alternatives considered
asyncio with `grpc.aio` (the handlers would need threads anyway for CPU work); one process per task (slow start, more
memory).
## Consequences
Handlers are easy to write and test without an event loop. A handler that does not check the event holds a slot; the
timeout of the task protects the system, not the thread.
