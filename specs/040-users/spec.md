# 040 — Dashboard users and `aion admin create`
Status: Planned
Phase: 5 · Requirements: FR-034, FR-038, FR-039, FR-041, FR-044, NFR-007 · ADRs: ADR-0137

## Context and goal

Phase 5 gives Aion its dashboard. Before there is a login (specs 041 to 043) it needs the people who log in: users with an
email, a password, a role (`admin` or `viewer`) and an active flag, stored by the `identity` module. This feature adds
them, the command that creates the first administrator, and the API that administers them (ADR-0137). The `users` table
already exists.

## Scope

In scope:

- In `internal/identity`: the user, its rules, the argon2id hasher, the PostgreSQL repository and the use cases.
- `aion admin create --email <email>`.
- `GET /api/v1/users`, `POST /api/v1/users` and `PATCH /api/v1/users/{id}`, for the role `admin`.
- Reading the role and the subject of a user token.
- The audit entries of the changes, the documentation.

Out of scope:

- Login, consent, sessions and the rate limit of the login (041), the screens (043, 049).
- Changing or resetting a password, deleting a user, OAuth2 clients.
- Roles on the routes of other modules (with the screens that need them).

## User stories

- As the owner of an installation, I want to create the first administrator from the command line, so that someone can
  enter the dashboard.
- As an administrator, I want to create users, change their role and deactivate them, so that only the right people have
  access.
- As a security reviewer, I want passwords to be stored only as slow hashes and never shown or logged.

## Acceptance criteria

- AC-040-01 — Given an email and a password, then a user is valid when the email is an address of at most 254 characters
  (spaces around it are removed) and the password has 12 to 128 characters and is not the email; otherwise the error
  names the field and never the value.
- AC-040-02 — Given a password, then it is stored as an argon2id PHC string with the parameters of ADR-0137 and a new salt
  each time; verifying accepts the right password, refuses another one, and refuses a hash that is not well formed.
- AC-040-03 — Given `aion admin create --email a@b.co` on a terminal, then it asks for the password twice without showing
  it and creates an active admin; two passwords that differ create nothing and exit with a non-zero code.
- AC-040-04 — Given no terminal, then the command reads one line of the standard input as the password; a wrong email or
  password, an email that already exists, a missing `--email` or a database that does not answer end with a non-zero code
  and a message without the password; no option or variable takes a password.
- AC-040-05 — Given `POST /api/v1/users` by an admin with an email, a password and a role, then it answers 201 with `id`,
  `email`, `role`, `active`, `created_at` and `updated_at`; a repeated email (in any case) is 409 and a wrong field 422.
- AC-040-06 — Given `GET /api/v1/users`, then an admin gets the users newest first with cursor pagination.
- AC-040-07 — Given `PATCH /api/v1/users/{id}` with `role` and/or `active`, then it changes them and answers the user; an
  unknown id is 404, an empty or unknown body 422.
- AC-040-08 — Given the only active admin, then deactivating or demoting it is 409, also when two requests try it at once
  on the two last admins.
- AC-040-09 — Given these routes, then no token is 401; a machine client, a `viewer`, and a token of a user who is no
  longer an active admin are 403.
- AC-040-10 — Given a creation, a change of role, a deactivation or a reactivation, then an audit entry records the
  entity `user`, its id, the action and the actor (the admin's id, or `cli`), in the same transaction; a change that
  changes nothing records nothing.
- AC-040-11 — Given any answer, log or audit entry, then it never has a password or a hash, and logs have no email.
- AC-040-12 — Given the README, `docs/ARCHITECTURE.md`, `docs/SPEC.md` and `api/openapi.yaml`, then they describe the
  command, the routes and the rules.

## Edge cases and errors

- A password with spaces or non-ASCII characters is accepted as it is; its length is counted in characters.
- An admin may deactivate or demote themselves when another active admin exists.
- Hashing takes 64 MiB: at most 4 hashes run at once in a process; the others wait.

## Non-functional notes

- Dependencies: argon2 of `golang.org/x/crypto` and `golang.org/x/term`, both of the Go project (BSD).

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-040-01 | FR-038 | `TestAC_040_01_Rules` |
| AC-040-02 | FR-038 | `TestAC_040_02_Argon2id` |
| AC-040-03 | FR-041 | `TestAC_040_03_ThePasswordIsAskedTwice` |
| AC-040-04 | FR-041 | `TestAC_040_04_OneLineOfTheStandardInput`, `TestAC_040_04_TheCommandFailsWithoutThePassword`, `TestAC_040_Users` |
| AC-040-05 | FR-039 | `TestAC_040_05_Create`, `TestAC_040_05_06_07_Routes`, `TestAC_040_Users` |
| AC-040-06 | FR-039 | `TestAC_040_06_List`, `TestAC_040_05_06_07_Routes`, `TestAC_040_Users` |
| AC-040-07 | FR-039 | `TestAC_040_07_Change`, `TestAC_040_05_06_07_Routes` |
| AC-040-08 | FR-039 | `TestAC_040_08_TheLastAdminStays`, `TestAC_040_Users` (two requests at once) |
| AC-040-09 | FR-044, NFR-007 | `TestAC_040_09_OnlyActiveAdmins`, `TestAC_040_09_ARouteThatNeedsARole`, `TestAC_040_09_UserClaims`, `TestAC_040_Users` |
| AC-040-10 | FR-034 | `TestAC_040_05_Create`, `TestAC_040_07_Change`, `TestAC_040_10_FailuresLeaveNothing`, `TestAC_040_Users` |
| AC-040-11 | NFR-007 | `TestAC_040_05_06_07_Routes`, `TestAC_040_04_TheCommandFailsWithoutThePassword`, `TestAC_040_Users` |
| AC-040-12 | FR-038 | `test_ac_040_12_the_documents_describe_the_users` |

## Open questions
- None.
