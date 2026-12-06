# ADR-0091 — One database transaction across modules travels in the context
Status: Accepted
Date: 2026-12-05
## Context
§8.1 saves the task, its outbox event and its audit entry in one transaction. The audit log belongs
to the `audit` module, and modules only talk through each other's `module.go`, where pgx types
cannot appear.
## Decision
- `shared/database` starts a transaction and puts it in the `context.Context`; the PostgreSQL
  adapters of any module use the transaction of the context when there is one.
- The application that needs atomicity asks for it through a `Transactor` port.
- The `adapters` of a module may import `shared/database`. `domain`, `ports` and `app` may not.
- `cmd/aion` builds the repositories and passes them to the modules.
## Alternatives considered
The `tasks` adapter writing the audit table itself; passing a pgx transaction through the public
API of `audit`; writing the audit entry after the commit.
## Consequences
Whether a call joins a transaction is not visible in its signature, so the tests cover that a
failure in any of the writes leaves nothing.
