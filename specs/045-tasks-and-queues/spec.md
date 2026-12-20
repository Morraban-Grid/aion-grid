# 045 — Tasks with their attempts in real time, and the queues
Status: In progress
Phase: 5 · Requirements: FR-042, FR-043 · ADRs: ADR-0140, ADR-0141, ADR-0142

## Context and goal

A person can log in (spec 043), but the screens are empty. This feature builds the ones of the first version
(ADR-0140): the tasks, one task with its attempts, and the queues, all changing as the system works.

## Scope

In scope:

- The list of tasks with filters and pages, the detail of a task with its attempts, and a form to submit a task.
- The queues with their numbers.
- Cancelling a task, and pausing and resuming a queue, for an administrator.
- The live updates of those screens.
- Only the screens that exist in the navigation; `/` shows the tasks.

Out of scope:

- Overview, workers, DLQ, cron schedules, users and OAuth2 clients (after 1.0, ADR-0140).
- Retrying a dead task (DLQ), charts, and a form built from the schema of each type.
- Any change in the API.

## User stories

- As an operator, I want to see a task go from queued to succeeded or failed without reloading, and why it failed.
- As an administrator, I want to submit a task, cancel it and pause a queue from the browser.
- As a viewer, I want to look without being offered what I cannot do.

## Acceptance criteria

- AC-045-01 — Given tasks, when `/tasks` opens, then they are listed from the newest with type, status, priority,
  attempts and time, each one with a link to its detail; with no tasks it says so.
- AC-045-02 — Given the filters of status, type and priority, then the list shows only those tasks, the filters are
  in the address, and a button loads the next page while there is one.
- AC-045-03 — Given a task, when `/tasks/{id}` opens, then its status, data, result or last error and each attempt
  with worker, times, outcome and error are shown in order; an unknown id says that the task does not exist.
- AC-045-04 — Given an open list or detail, when a task changes, then the screen shows it within a few seconds
  without reloading, reading at most once a second.
- AC-045-05 — Given an administrator, then a form submits a task with type, priority and a payload in JSON, showing
  its schema and offering an example to start from; a payload that is not JSON or that the API refuses says why and keeps what
  was written; an accepted one opens the detail of the task.
- AC-045-06 — Given an administrator and a task that can still be cancelled, then a button cancels it after a
  confirmation, and the answer of the API is shown if it refuses.
- AC-045-07 — Given `/queues`, then the eight queues show runtime, priority, depth per state, processed and failed
  today, latency and whether they are paused, and they change without reloading.
- AC-045-08 — Given an administrator, then each queue can be paused or resumed.
- AC-045-09 — Given a viewer, then there is no form to submit and no button to cancel, pause or resume.
- AC-045-10 — Given the stream of events is lost, the token is renewed or `stream.reset` arrives, then the dashboard
  connects again with the current token, waiting longer after each failure, and reads the screen again; leaving or
  logging out closes the stream.
- AC-045-11 — Given any of these screens, then loading and failures are said with a way to try again, the tables and
  fields have names, and it works with a keyboard and on a narrow screen.
- AC-045-12 — Given the navigation, then it offers only Tasks and Queues, and `/` shows the tasks.
- AC-045-13 — Given the whole system running with its workers, then a submitted task reaches `succeeded` on the
  screen of its detail without reloading, checked in a real browser.

## Edge cases and errors

- The data of a task is shown as text, never as markup.
- A 429 keeps what is on the screen and says to wait.
- A queue or a task that changed meanwhile is read again after a refused action.

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-045-01 | FR-042 | `web/src/routes/screens.test.tsx` "AC-045-01 the list of tasks" |
| AC-045-02 | FR-042 | `web/src/routes/screens.test.tsx` "AC-045-02 filters and pages" |
| AC-045-03 | FR-042 | `web/src/routes/screens.test.tsx` "AC-045-03 the detail of a task" |
| AC-045-04 | FR-043 | `web/src/lib/events/follow.test.ts` "AC-045-04 what an event makes old" |
| AC-045-05 | FR-042 | `web/src/routes/screens.test.tsx` "AC-045-05 submitting a task" |
| AC-045-06 | FR-042 | `web/src/routes/screens.test.tsx` "AC-045-06 cancelling" |
| AC-045-07 | FR-042, FR-043 | `web/src/routes/screens.test.tsx` "AC-045-07 the queues" |
| AC-045-08 | FR-042 | `web/src/routes/screens.test.tsx` "AC-045-08 pause and resume" |
| AC-045-09 | FR-042 | `web/src/routes/screens.test.tsx` "AC-045-09 a viewer" |
| AC-045-10 | FR-043 | `web/src/lib/events/follow.test.ts` "AC-045-10 a lost stream" |
| AC-045-11 | FR-042 | `web/src/routes/screens.test.tsx` "AC-045-11 failures"; browser check (narrow screen) |
| AC-045-12 | FR-042 | `web/src/app/app.test.tsx` "offers only the screens that exist", "shows the tasks at the first address" |
| AC-045-13 | FR-043 | manual: README "Tasks and queues in the dashboard" (run in a headless Chromium on 2026-12-20) |

## Open questions
- None.
