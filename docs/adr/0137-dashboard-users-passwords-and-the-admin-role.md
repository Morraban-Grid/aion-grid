# ADR-0137 — Dashboard users: passwords and the admin role
Status: Accepted
Date: 2026-12-18
## Context
The design asks for dashboard users stored in Aion with an argon2id hash and a role (FR-038, FR-039, FR-041). It does not
say how the first password is given, which passwords are accepted, where the user routes live before there is a login, or
how a route asks for a role.
## Decision
- `aion admin create --email <email>` asks for the password twice without showing it. Without a terminal it reads one
  line from the standard input. It is never an argument or an environment variable.
- A password has 12 to 128 characters, is not the email (ignoring case) and has no rules of composition.
- The hash is argon2id with 64 MiB, 3 iterations and 2 threads, a random salt of 16 bytes and a key of 32 bytes, in the
  PHC string format, so that the parameters can change later.
- Spec 040 adds `/api/v1/users`. These routes need the role `admin` of a user token, not a scope: the claim `role` and the
  subject (the id of the user). A machine client has no role and is refused. The service also checks that the subject is
  still an active admin in the database, so that a demotion applies at once.
- The last active admin cannot be deactivated or demoted.
## Alternatives considered
The password in an environment variable (stays visible); a generated password; rules of composition (NIST advises
against them); a scope for machine clients to manage users (a client could create admins).
## Consequences
Until specs 041 to 043 give user tokens, these routes are only reachable with test tokens. Spec 041 has to put `role` in
the access token as a top-level claim.
