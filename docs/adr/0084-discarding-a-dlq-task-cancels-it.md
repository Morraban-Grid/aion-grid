# ADR-0084 — Discarding a DLQ task cancels it
Status: Accepted
Date: 2026-12-05
## Context
FR-024 lets admins discard tasks in `failed` or `dead`, but the state machine (§6.2) has no
transition for it.
## Decision
Discarding moves the task from `failed` or `dead` to `cancelled`. It is a separate operation from
cancellation: a client that cancels a `failed` or `dead` task still gets a conflict (FR-027).
## Alternatives considered
Deleting the task at once; keeping its state and adding a "discarded" mark.
## Consequences
The state machine gets two transitions, still with 9 states and no schema change. The discarded
task keeps its history until retention deletes it. Specs 027 and 032 audit the discard, which is
how it is told apart from a cancellation.
