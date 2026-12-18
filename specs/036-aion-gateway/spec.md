# 036 — `aion gateway` role (Asynq `py.*` ↔ gRPC stream)
Status: In progress
Phase: 4 · Requirements: FR-018, FR-019, FR-026 (gRPC `Cancel`), FR-028, FR-029, FR-030 · ADRs: ADR-0128, ADR-0129, ADR-0130

## Context and goal

Python tasks wait in the queues `py.critical`, `py.high`, `py.default` and `py.low`. Python workers do not read Redis:
they open one gRPC stream to the Worker Gateway (the contract of spec 035). This feature makes the `aion gateway` role
real: it takes the jobs of the `py.*` queues with Asynq, gives each one to a connected Python worker, waits for the
`Result`, and answers the broker so that attempts, timeouts, cancellation, retries and the DLQ work exactly as for Go
tasks. The Python worker itself is spec 037; here the other end of the stream is a Go test client.

## Scope

In scope:

- The role `aion gateway`: the health endpoints (already there), a gRPC server with `WorkerService`, and an Asynq server
  for the `py.*` queues that uses the same runner as the Go worker (ADR-0128).
- The authentication of the workers with a token and their sessions (ADR-0129).
- The writing of the Python workers in the `workers` table, the assignment of jobs by free slots, the `Cancel` of
  cancelled and timed out tasks, the loss of a worker, the draining of a worker and the graceful stop of the gateway.
- The settings `AION_GATEWAY_GRPC_ADDR` (default `127.0.0.1:50061`, ADR-0130), `AION_GATEWAY_TOKEN` (required) and
  `AION_GATEWAY_CONCURRENCY` (default 100).
- The ending `lost` of an attempt, the id of the Python worker in the attempt, and the documentation.

Out of scope:

- The Python worker and its image (spec 037) and the handlers `csv.process` and `image.resize` (specs 038, 039).
- Registering Python task types in the registry of the API (the specs of their handlers).
- Storing or showing `Progress` (it is accepted and ignored; progress streaming is v2).
- TLS and mTLS (v2), metrics and traces of the gateway (phase 6), the manifests (phase 7).

## User stories

- As an operator, I want Python tasks to be retried, cancelled, timed out and sent to the DLQ like the Go ones, so that
  there is one set of rules.
- As an operator, I want tasks to wait, not fail, when no Python worker is connected, so that starting the workers late
  loses nothing.
- As a developer of the Python SDK, I want a gateway that follows the contract and tells me why it refuses a stream.

## Acceptance criteria

- AC-036-01 — Given `aion gateway` with the database, Redis and `AION_GATEWAY_TOKEN`, then it listens for gRPC on
  `AION_GATEWAY_GRPC_ADDR`, serves `/healthz` and `/readyz` (ready only when PostgreSQL and Redis answer), and takes
  only the queues `py.*`; without the token it does not start and the error names `AION_GATEWAY_TOKEN`.
- AC-036-02 — Given a `Connect` without the metadata `authorization: Bearer <token>`, or with another token, then the
  call ends with `UNAUTHENTICATED` and no worker is registered; with the right token it is accepted; the token never
  appears in the logs.
- AC-036-03 — Given a stream whose first message is not `Register`, or whose `Register` has a `worker_id` that is not
  a UUID, no task type or a concurrency below 1, then the call ends with `INVALID_ARGUMENT` naming the field.
- AC-036-04 — Given a valid `Register`, then the gateway answers `Registered` with the same `worker_id` and
  `heartbeat_interval_seconds` equal to `AION_HEARTBEAT_INTERVAL`, and the `workers` table has the worker as `active`,
  runtime `python`, the queues `py.*`, its concurrency, and the time of the registration.
- AC-036-05 — Given a `py.*` job whose type a connected worker declares and that has a free slot, then the worker
  gets an `Assignment` with the task id, type, payload, attempt number, a deadline (now plus the timeout of the task)
  and the trace context; the task is `running`, and its attempt records the id of that worker.
- AC-036-06 — Given several workers that declare the type, then the one with the most free slots gets the job (the one
  with the lowest id in a tie), and a worker never has more assignments than its concurrency.
- AC-036-07 — Given a `Result`, then `OUTCOME_SUCCESS` ends the attempt as succeeded with its `result_json` and
  `result_refs`; `OUTCOME_RETRYABLE_ERROR` as a retryable failure with its error text (retry with backoff, then DLQ);
  `OUTCOME_PERMANENT_ERROR` as a permanent failure (FR-021); `OUTCOME_CANCELLED` and `OUTCOME_UNSPECIFIED` as a
  retryable failure with a text that says what the worker sent, unless the task was cancelled by its client; a `Result`
  for a task that is not in flight is ignored.
- AC-036-08 — Given an attempt that exceeds the timeout of its task, then the gateway sends `Cancel` with the reason
  `timeout` and the attempt ends as `timeout` (FR-023); the `Result` that comes later is ignored and the slot is free.
- AC-036-09 — Given a client that cancels a running Python task, then the worker gets `Cancel` with the task id and the
  reason; when the `Result` comes (any outcome) the task ends `cancelled`, and if it never comes the timeout ends it.
- AC-036-10 — Given a job that no connected worker can take (none declares the type, or all the slots are full for
  2 s), then the job waits: the task stays `queued`, no attempt is recorded, no retry is spent, and the broker delivers
  it again after 10 s; when a worker connects, it runs.
- AC-036-11 — Given a worker whose stream breaks, or that is silent for `AION_HEARTBEAT_INTERVAL ×
  AION_HEARTBEAT_MISSES`, then its row is `lost`, the attempts it had end with the outcome `lost`, and the tasks go back
  to `queued` without spending a retry and run again on another worker.
- AC-036-12 — Given a `Heartbeat`, then `last_heartbeat_at` and `running_count` of the row are updated; given
  `Draining`, then the row is `draining`, the worker gets no new assignments and the ones in flight finish; when its
  stream ends after that, the row is `stopped`.
- AC-036-13 — Given a second `Connect` with the `worker_id` of a connected worker, then the first session is closed
  and its tasks end as `lost`, and the new session is the active one.
- AC-036-14 — Given SIGTERM, then `/readyz` answers 503, the gateway takes no more jobs, sends `Shutdown` with the
  grace seconds to every worker and waits for the assignments in flight within `AION_SHUTDOWN_GRACE`; the ones that are
  still running when the time ends go back to `queued` without spending a retry (outcome `requeued`); the streams are
  closed, the rows are `stopped` and the process exits with code 0 within the grace.
- AC-036-15 — Given `Progress` or a message with no known member, then the gateway keeps the stream open and ignores it
  (`Progress` is logged at debug level without its text).
- AC-036-16 — Given a Go worker and the gateway running at the same time, then each takes only its own queues: `go.*`
  tasks run on the Go worker and `py.*` tasks on the Python worker.
- AC-036-17 — Given the logs of the gateway, then they have the worker id and the task id when they apply, and never the
  payload, the result, the token or the error text of a worker.
- AC-036-18 — Given the README, `docs/ARCHITECTURE.md` §8.4 and §17, `docs/SPEC.md` §12, `.env.example` and the script
  that makes `.env`, then they describe the role, its three settings, the token and the local port 50061 against the
  50051 of the cluster.

## Edge cases and errors

- A worker that declares a task type that the registry does not know receives its jobs only if they exist; a task type
  cannot be submitted until its handler spec registers it.
- A `Result` that arrives after the stream broke is lost with the stream; the task runs again (at least once).
- Redis or PostgreSQL down: the role keeps its streams, answers `/readyz` 503 and its runner waits and retries like the
  Go worker does (ADR-0101, spec 030).
- A worker that sends `Register` twice on a stream: the second one is ignored with a warning.
- A payload or a result larger than the limit of gRPC messages (4 MiB) cannot happen: the limits of the API are
  256 KiB and 64 KiB.
- Two gateways may run: each worker has one stream to one of them, and each takes jobs for its workers only.

## Non-functional notes

- Python tasks are run at least once, like the Go ones (idempotent handlers).
- The gateway does not read payloads except to hand them over, and keeps no task data after the attempt ends.
- The assignment of a job takes no database query besides the ones of the runner.

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-036-01 | FR-018 | `TestAC_036_01_GatewaySettings`, `TestAC_036_01_TheTokenIsRequiredAndNeverShown`, `TestAC_036_01_GatewayConcurrency`, `TestAC_036_01_TheGatewayNeedsItsToken`, `TestAC_036_01_TheOtherRolesDoNotNeedTheToken`, `TestAC_007_02_RoleStarts` (gateway) |
| AC-036-02 | FR-018 | `TestAC_036_02_TheTokenIsRequired` |
| AC-036-03 | FR-018 | `TestAC_036_03_ABadRegistrationNamesTheField`, `TestAC_036_03_ABadFirstMessageIsInvalidArgument` |
| AC-036-04 | FR-018, FR-029 | `TestAC_036_04_ARegisteredWorkerIsAnActivePythonWorker`, `TestAC_036_04_RegisteredAnswersWithTheHeartbeatInterval`, `TestAC_036_APythonWorkerRunsAJob` |
| AC-036-05 | FR-018, FR-019 | `TestAC_036_05_07_TheJobGoesToTheWorkerAndItsResultEndsTheAttempt`, `TestAC_036_05_07_AnAssignmentReachesTheClientAndItsResultReachesTheGateway`, `TestAC_036_05_TheAttemptHasTheWorkerOfTheDelivery`, `TestAC_036_05_TheRunnerAsksTheSetOfHandlers`, `TestAC_036_APythonWorkerRunsAJob` |
| AC-036-06 | FR-018 | `TestAC_036_06_TheWorkerWithMostFreeSlotsIsChosen`, `TestAC_036_06_NoWorkerWithAFreeSlotIsNoChoice`, `TestAC_036_06_AWorkerNeverHasMoreThanItsConcurrency`, `TestAC_036_06_TheWorkerWithMoreFreeSlotsGetsTheJob` |
| AC-036-07 | FR-018, FR-020, FR-021 | `TestAC_036_07_EachOutcomeEndsTheAttemptItsWay`, `TestAC_036_07_AResultForNoTaskIsIgnored`, `TestAC_036_07_TheOutcomesAreTranslated`, `TestAC_036_07_RetryableAndPermanentResults` |
| AC-036-08 | FR-023 | `TestAC_036_08_ATimeoutSendsCancelAndALateResultIsIgnored`, `TestAC_036_08_ATimeoutCancelsTheJobAndALateResultIsIgnored` |
| AC-036-09 | FR-026 | `TestAC_036_09_ACancelledTaskSendsCancelAndWaitsForTheResult`, `TestAC_036_09_ACancelledTaskIsToldToStop` |
| AC-036-10 | FR-018 | `TestAC_036_10_WithoutAWorkerTheJobWaitsAndNoAttemptStarts`, `TestAC_036_10_AFullFleetMakesTheJobWaitAndAFreedSlotLetsItRun`, `TestAC_036_10_WithoutAWorkerTheJobWaits`, `TestAC_036_10_AFullWorkerLeavesTheNextJobWaiting` |
| AC-036-11 | FR-028, FR-029 | `TestAC_036_11_ABrokenStreamLosesTheWorkerAndRequeuesItsTasks`, `TestAC_036_11_ASilentWorkerIsLostAfterTheMisses`, `TestAC_036_11_ASessionThatCannotBeWrittenIsLost`, `TestAC_036_11_AStreamThatEndsWithoutDrainingIsALostWorker`, `TestAC_036_11_ALostWorkerEndsTheAttemptAsLostAndRequeues`, `TestAC_036_11_ALostAttemptRequeuesWithoutSpendingARetry`, `TestAC_036_11_ABrokenStreamLosesTheWorkerAndTheTaskGoesToAnother`, `TestAC_036_11_ASilentWorkerIsLost` |
| AC-036-12 | FR-029 | `TestAC_036_12_AHeartbeatUpdatesTheRow`, `TestAC_036_12_ADrainingWorkerGetsNoNewJobsAndIsStoppedWhenItLeaves`, `TestAC_036_12_AHeartbeatAndDrainingAreWrittenToTheRegistry`, `TestAC_036_12_DrainingAndStopped` |
| AC-036-13 | FR-029 | `TestAC_036_13_ASecondConnectionWithTheSameIdReplacesTheFirst`, `TestAC_036_13_TheSameIdReplacesTheOldSession` |
| AC-036-14 | FR-030, NFR-012 | `TestAC_036_14_TheStopTellsTheWorkersAndRequeuesWhatDoesNotFinish`, `TestAC_036_14_AJobThatFinishesInTheGraceIsNotRequeued` (app and integration), `TestAC_036_14_TheClientGetsShutdown`, `TestAC_036_14_TheStopTellsTheWorkersAndRequeuesTheJobsLeft` |
| AC-036-15 | FR-018 | `TestAC_036_15_ProgressAndUnknownMessagesKeepTheStreamOpen` |
| AC-036-16 | FR-018 | `TestAC_036_16_TheGatewayTakesOnlyPythonJobs`, `TestAC_019_15_OnlyTheWorkerRunsGoQueues` (the gateway does not take Go queues) |
| AC-036-17 | NFR | `TestAC_036_17_TheLogsNeverHaveWhatTheTasksCarry`, `TestAC_036_05_07_TheJobGoesToTheWorkerAndItsResultEndsTheAttempt` (logs), `TestAC_036_02_TheTokenIsRequired` (logs) |
| AC-036-18 | FR-018 | `test_ac_036_18_the_documents_describe_the_gateway`, `test_ac_036_18_the_env_files_have_the_gateway_settings` |

## Open questions
- None.
