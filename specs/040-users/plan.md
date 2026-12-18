# 040 — Plan

## Modules and layers touched

- `internal/identity`:
  - `domain`: `User`, `Role`, the rules of email and password, and `Principal` with `Subject` and `Role`; `Requirement`
    gets a `Role`.
  - `ports`: `UserRepository`, `PasswordHasher`, `Transactor`, `AuditRecorder` (with its own entry type).
  - `app`: `Users` (create, list, change, bootstrap) and `Authorize` for roles.
  - `adapters/argon2`, `adapters/postgres` (sqlc, `db/queries/users.sql`), `adapters/http` (the three routes),
    `adapters/jwt` (reads `sub` and `role`).
  - `module.go`: `NewUsers`, `UserScopes()`.
- `cmd/aion`: the command `admin create`, the wiring of the routes, and the adapter from the audit port of `identity` to
  the `audit` module. `audit` already imports `identity`, so `identity` cannot import `audit`: the port and the adapter
  in the composition root avoid the cycle.
- `api/openapi.yaml` and the generated server; `.go-arch-lint.yml` (the adapters of `identity` may use the database).

## Domain changes (entities, states, errors)

`User {ID, Email, PasswordHash, Role, Active, CreatedAt, UpdatedAt}`. Errors use the kinds of the kernel: invalid input
(422), conflict (409: repeated email, last admin), not found (404), forbidden (403).

## Ports (new/changed interfaces)

- `UserRepository`: `Insert`, `ByID`, `List(after, limit)`, `LockActiveAdmins`, `Update`.
- `PasswordHasher`: `Hash`, `Verify` (the login of spec 041 uses it).
- `AuditRecorder`: `Record(ctx, {EntityID, Action, From, To, Actor})`.

## Application

- `Create(actor, input)`: check the rules, hash outside the transaction, then in one transaction check that the actor is
  an active admin, insert and audit.
- `Bootstrap(input)`: the same without the check of the actor, with the actor `cli`.
- `Change(actor, id, {role, active})`: in one transaction, lock the active admins (ordered by id), check the actor,
  apply, refuse if no active admin would remain, update and audit each change.
- `List(actor, cursor, limit)`: check the actor and read newest first (ids are UUIDv7).

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

`GET /api/v1/users`, `POST /api/v1/users`, `PATCH /api/v1/users/{id}`; unknown fields are refused, as the schedules do.

## Data changes (migrations)

None: the table `users` exists.

## Error handling and idempotency

A repeated email is a conflict. Hashing is limited to 4 at once. No message carries a password, a hash or an email.

## Observability (logs, metrics, spans)

Logs: the id of the user and the action.

## Test strategy

| AC | Tests |
|---|---|
| 01 | unit tests of `domain` |
| 02 | unit tests of the hasher |
| 03, 04 | tests of the command with a fake terminal and input; integration with PostgreSQL |
| 05–10 | unit tests of `app` with fakes; unit tests of the handler; integration with PostgreSQL, also two demotions at once |
| 11 | the same tests check answers, logs and audit entries |
| 12 | `tests/repo/test_users.py` |

## New dependencies (pinned versions and license)

Both are already in `go.sum` as indirect and become direct, with no change of version:

- `golang.org/x/crypto v0.58.0` (BSD-3-Clause), for argon2.
- `golang.org/x/term v0.47.0` (BSD-3-Clause), to read a password without echo.

## Risks

- The audit log accepts a fixed set of entities or actions in some query or check: verified in the integration test.
- Hashing with 64 MiB slows tests: the hasher takes its parameters, and tests of the use cases use a fake.
