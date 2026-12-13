# ADR-0116 — Rules of a cron tick
Status: Accepted
Date: 2026-12-13
## Context
FR-013 to FR-015: schedules live in the database, a tick creates a regular task, and only one scheduler
fires ticks. Several details are not in the requirements.
## Decision
- Expressions have 5 fields (`minute hour day-of-month month day-of-week`) with lists, ranges and steps,
  or one of `@hourly`, `@daily`, `@weekly`, `@monthly`. They are read in the time zone of the schedule
  (an IANA name, default `UTC`). There are no seconds and no `@every`.
- A tick that is due is fired only if it is at most one minute late. If the scheduler had no leader, or was
  down, for longer, the missed ticks are skipped without making up for them: the next tick is the next one
  in the future, and the log says how many were skipped.
- A tick creates the task in the same transaction that moves the schedule to its next tick, through the
  submission of the `tasks` module (same validation, same outbox). The task belongs to the client
  `cron:<schedule name>`, and its idempotency key is `cron:<schedule id>:<tick as Unix seconds>`, so a
  tick cannot make two tasks even if two schedulers got there.
- A schedule that cannot create its task (the type was removed, the payload no longer fits its schema)
  logs an error, creates nothing and moves to its next tick, so that it does not fail every second.
- A stored expression that cannot be read any more (the database was edited by hand) pauses its schedule and
  logs an error, because there is no next tick to move to.
- The leader is the scheduler that holds a PostgreSQL advisory lock, taken with `pg_try_advisory_lock` on a
  connection that it keeps. If the connection is lost the lock is lost and another scheduler takes it.
- Names are unique, 1 to 100 characters, and the prefix `system.` is reserved for the built-in schedules
  (the retention job, spec 032).
## Alternatives considered
Seconds in the expression; making up for every missed tick or for one; a lease row in a table instead of an
advisory lock; leaving the failed ticks to be retried at every poll.
## Consequences
The tests cannot wait a minute for a tick: they store `next_fire_at` in the past. One new setting,
`AION_CRON_POLL`, says how often the leader looks for due schedules.
