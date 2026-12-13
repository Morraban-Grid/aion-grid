# ADR-0119 — The system schedules are protected
Status: Accepted
Date: 2026-12-13
## Context
ADR-0116 reserved the prefix `system.` for the built-in schedules. The one of the retention job is stored like
any other, so the API of the schedules could remove it, and then nothing would clean the database.
## Decision
A schedule whose name starts with `system.` can be paused, resumed and read, and its `cron_expr` and
`timezone` can be changed. It cannot be deleted, renamed or have its `task_type`, `payload` or `priority`
changed: those requests answer 409.
## Alternatives considered
Only pause and resume (its time could not be moved); no protection (it could be deleted by mistake).
## Consequences
Pausing the retention is possible and is audited like any change; deleting it needs a migration.
