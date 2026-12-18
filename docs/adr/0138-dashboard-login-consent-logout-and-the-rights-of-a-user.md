# ADR-0138 — Dashboard login, consent and logout, and the rights of a user
Status: Accepted
Date: 2026-12-18
## Context
FR-037 asks for Authorization Code with PKCE through Hydra, with login and consent screens of Aion. The design does not
say how long a session is remembered, whether there is a logout, who registers the dashboard as a client of Hydra, or how
a person gets rights on the routes that ask for the scopes of machine clients.
## Decision
- A login is remembered by Hydra for 8 hours, without a checkbox. The dashboard renews its token through that session and
  keeps tokens in memory only; it asks for no refresh token.
- There is a logout: the API accepts the logout challenge of Hydra, which ends the remembered session.
- `aion admin dashboard-client` creates or updates the public PKCE client `aion-dashboard` in Hydra, with access tokens
  of 15 minutes, so that a deactivation or a demotion reaches the tokens soon. `make dev-deps` runs it.
- Consent is accepted without asking for the client `aion-dashboard` and refused for any other client.
- At consent the scopes follow the role that the database has at that moment: an `admin` gets every scope, a `viewer` only
  those that read (tasks, DLQ, schedules, queues, workers and events). The token carries `role` as a top-level claim.
- For a user token the API takes the id of the user as the client of the request, so that the audit log, the idempotency
  keys and the rate limit (20 requests per second) are of the person and not of the dashboard.
## Alternatives considered
A "remember me" checkbox; no remembered session; rights decided screen by screen; registration by the API at start.
## Consequences
No route of the other modules changes. A new scope has to be placed in one of the two roles. A token already given keeps
its rights until it expires, at most 15 minutes, except on the user routes, which look at the database (ADR-0137).
