# ADR-0128 — The gateway runs Python tasks with the runner of the Go worker
Status: Accepted
Date: 2026-12-18
## Context
`aion gateway` takes the jobs of the `py.*` queues and gives them to Python workers over gRPC (spec 036). The Go worker
already has a runner (spec 019 onwards) that starts and ends the attempts, applies the timeout, the cancellation,
the retries and the stop, and answers the broker. `docs/ARCHITECTURE.md` §8.4 says the gateway must behave "exactly as
for Go tasks", and asks this spec to confirm how a job waits when no Python worker is connected.
## Decision
- The gateway uses the same `Runner`. For each task type a worker declares, the "handler" is a remote one: it sends
  the `Assignment` to a chosen worker and waits for the `Result`, the end of its context (timeout or cancellation:
  it sends `Cancel`) or the loss of the worker.
- The runner finds its handlers through an interface, so that the gateway can answer "is there a handler?" with "a
  connected worker declares this type" and the set changes as workers come and go.
- A job is given to a worker only when one that declares the type has a free slot (its `concurrency` minus the
  assignments it has). When there is none after a short wait (2 s) the job waits as a job without handler does
  (ADR-0101): the task stays `queued`, no attempt is recorded, the broker delivers it again after 10 s and no retry
  is spent. This is the "NoWorkerAvailable" case of §8.4; no special error type is needed.
- A worker that is lost with a task in flight ends the attempt as `lost`: a new ending kind, `EndLost`, records the
  outcome `lost`, returns the task to `queued` and spends no retry, like an interrupted attempt does.
- The attempt records the id of the Python worker (the runner takes it from the delivery when it is set), not the
  one of the gateway.
## Alternatives considered
- A second runner only for Python: two copies of the rules of timeout, cancel and retry.
- An error type that the broker counts as no failure (the idea of §8.4): the runner would have started an attempt
  already, which would show a wrong attempt in the history.
## Consequences
The Python tasks follow the same rules as the Go ones with no new code in `tasks`, except the ending `lost`.
A slow or absent Python fleet shows as tasks that stay `queued`, which the dashboard already shows.
