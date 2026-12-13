# 029 — Worker registry, heartbeats and lost-worker detection
Status: Planned
Phase: 3 · Requirements: FR-028, FR-029 · ADRs: ADR-0113, ADR-0114

## Context and goal

Nothing records which workers exist. The table `workers` has been in the schema since spec 008, but
no one writes it. This feature makes every Go worker register itself, send a heartbeat every 10 s and
say when it stops, and makes the scheduler mark as `lost` the worker that stops sending heartbeats
(30 s). The registry is what the list of workers (spec 033) and the dashboard will show. The tasks
of a lost worker already come back through the lease of Asynq (spec 019); this feature does not touch
them (ADR-0113).

## Scope

In scope:

- The `worker` role registers a row in `workers` before it takes jobs, with its id, runtime `go`, host
  name, queues, concurrency, status `active`, `running_count` 0 and the start time (ADR-0114).
- A heartbeat every `AION_HEARTBEAT_INTERVAL` (10 s) with the time and the number of running attempts,
  in its own goroutine.
- The status `draining` when the worker starts to stop and `stopped` when it has finished.
- A detector in the `scheduler` role: workers that are `active` or `draining` and whose last heartbeat is
  older than `AION_HEARTBEAT_INTERVAL × AION_HEARTBEAT_MISSES` become `lost`.
- A `lost` worker that sends a heartbeat is `active` again.
- The deletion of `lost` and `stopped` workers whose last heartbeat is older than `AION_WORKER_RETENTION`
  (24 h).
- The README.

Out of scope:

- Changing tasks or executions when a worker is lost (ADR-0113), and returning the unfinished tasks on a
  stop (spec 030).
- The API, the metric and the events of the workers (specs 033 and 034).
- Python workers and the gateway (specs 036 and 037).
- A migration: the table and its index exist.

## User stories

- As an operator, I want to know which workers are alive, so that I can see the capacity of the system.
- As an operator, I want a worker that died to be marked as lost, so that nobody counts on it.

## Acceptance criteria

- AC-029-01 — Given a worker that starts, then before it takes any job there is a row for it with its id
  (the one of its executions), runtime `go`, its host name, the names of its queues, its concurrency,
  status `active`, `running_count` 0 and `started_at` and `last_heartbeat_at` of the start.
- AC-029-02 — Given a running worker, when the heartbeat interval passes, then `last_heartbeat_at` is the
  current time and `running_count` is the number of attempts that run at that moment.
- AC-029-03 — Given that the database cannot be saved to, when a heartbeat is due, then the worker goes on
  running its jobs, logs a warning without secrets, and the next heartbeat tries again; a heartbeat that
  finds its row missing inserts it again.
- AC-029-04 — Given a heartbeat that is busy waiting for the database, then it does not delay the jobs,
  and a handler that uses all the CPU time of its goroutines does not stop the heartbeats from being sent
  (they have their own goroutine and no lock in common with the runner).
- AC-029-05 — Given an `active` or `draining` worker whose last heartbeat is older than the interval times
  the misses, when the detector runs, then its status is `lost` and the log says `worker lost` with its id
  and last heartbeat; a worker at exactly the limit is still alive.
- AC-029-06 — Given a worker that is `lost`, when it sends a heartbeat, then it is `active` again and the
  log says `worker back`; a worker that is `stopped` is not changed by a heartbeat.
- AC-029-07 — Given a lost worker, then no task and no execution change (the detector never reads them).
- AC-029-08 — Given a worker that is asked to stop, then its status is `draining` while its attempts
  finish and `stopped` with `running_count` 0 when it is done, inside the grace period; if the database
  cannot be reached the stop goes on, the problem is logged and the detector marks it `lost` later.
- AC-029-09 — Given workers `lost` or `stopped` whose last heartbeat is older than the retention, when the
  detector runs, then their rows are deleted; the ones that are `active` or `draining` and the ones within
  the retention are not.
- AC-029-10 — Given several schedulers that run the detector at the same time, then each worker is marked
  or deleted once and no error is raised.
- AC-029-11 — Given `AION_HEARTBEAT_INTERVAL`, `AION_HEARTBEAT_MISSES` or `AION_WORKER_RETENTION` that
  are not positive, then the process refuses to start and names the variable.
- AC-029-12 — Given a real worker that is killed without time to stop (its process ends), then after the
  limit the scheduler marks it `lost` while the others stay `active`.

## Edge cases and errors

- A worker that restarts has a new id: the old row is `lost` (or `stopped`) and is deleted after the
  retention.
- Two workers with the same host name are two rows.
- A heartbeat that arrives after the row was deleted by the retention registers the worker again as
  `active`.
- A clock that is some seconds off does not matter: the limit is 30 s. A clock that is off by more than
  the limit marks the worker as lost, and its next heartbeat brings it back.
- The detector never fails the scheduler: a database error is logged and the loop tries again after
  the interval.

## Non-functional notes

- The detector and the heartbeat are one statement each, and they do not take locks on tasks.
- The logs name the worker (`worker_id`) and never the payload of a task.
- The index `(status, last_heartbeat_at)` serves the detector and the retention.

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-029-01 | FR-028 | `TestAC_029_01_TheWorkerIsRegisteredBeforeItWorks`, `TestAC_029_01_02_AWorkerRegistersAndBeats` |
| AC-029-02 | FR-028 | `TestAC_029_02_EveryBeatStoresTheTimeAndTheCount`, `TestAC_029_02_TheRunnerCountsTheAttemptsThatRun`, `TestAC_029_01_02_AWorkerRegistersAndBeats` |
| AC-029-03 | FR-028 | `TestAC_029_03_AFailedBeatDoesNotStopTheWorker`, `TestAC_029_03_AMissingRowIsRegisteredAgain`, `TestAWorkerThatCannotRegisterWorksAndIsRegisteredLater` |
| AC-029-04 | FR-028 | `TestAC_029_04_BeatsDoNotWaitForTheWork`, `TestAC_029_02_TheRunnerCountsTheAttemptsThatRun` |
| AC-029-05 | FR-029 | `TestAC_029_05_TheLimit`, `TestAC_029_05_TheDetectorMarksTheWorkersThatAreSilent`, `TestAC_029_05_06_07_09_TheSchedulerMarksAndDeletes` |
| AC-029-06 | FR-029 | `TestAC_029_06_ALostWorkerThatBeatsIsBack`, `TestAStoppedWorkerIsNotChangedByABeat`, `TestAC_029_06_ALostWorkerThatBeatsIsActiveAgain` |
| AC-029-07 | FR-029 | `TestAC_029_05_06_07_09_TheSchedulerMarksAndDeletes` |
| AC-029-08 | FR-028 | `TestAC_029_08_DrainingThenStopped`, `TestAC_029_08_AStopWithTheDatabaseDownGoesOn`, `TestAC_029_08_AWorkerThatStopsIsStopped` |
| AC-029-09 | FR-029 | `TestAC_029_09_TheDetectorDeletesTheOldOnes`, `TestAnOldActiveWorkerIsMarkedLostAndDeletedInOneRound`, `TestAC_029_05_06_07_09_TheSchedulerMarksAndDeletes` |
| AC-029-10 | FR-029 | `TestAC_029_10_SeveralDetectorsMarkEachWorkerOnce` |
| AC-029-11 | FR-028 | `TestAC_006_03_InvalidValues`, `TestAC_006_01_Defaults` |
| AC-029-12 | FR-029 | `TestAC_029_12_OnlyTheWorkerThatStopsBeatingIsLost` |

## Open questions
- None.
