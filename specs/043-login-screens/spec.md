# 043 — Login and consent screens
Status: In progress
Phase: 5 · Requirements: FR-037, FR-042, FR-044, NFR-007 · ADRs: ADR-0138, ADR-0139, ADR-0141

## Context and goal

The API answers the challenges of Hydra (spec 041) and the dashboard exists (spec 042). This feature lets a person log
in from the browser, stay logged in and log out.

## Scope

In scope:

- The pages `/auth/login`, `/auth/consent`, `/auth/callback` and `/auth/logout`.
- Authorization Code with PKCE, the token in memory, its renewal and its use by the API client.
- Every other page asks for a logged in person. Their email, their role and a logout button.

Out of scope:

- The content of the screens (045). Change and reset of passwords.

## User stories

- As a user, I want to log in once and work all day, and to log out when I leave.

## Acceptance criteria

- AC-043-01 — Given no token, when a page of the dashboard opens, then the browser goes to Hydra with PKCE (S256),
  a random `state` and the audience of the API, and after logging in it comes back to that page.
- AC-043-02 — Given `/auth/login` with a challenge of a person that Hydra does not know, then there is a form of email
  and password; a right one continues the flow.
- AC-043-03 — Given a wrong email or password, then the form says so and keeps the email; after too many attempts it
  says how long to wait; if the API does not answer it says that and allows another try.
- AC-043-04 — Given a challenge that Hydra already knows, or a consent challenge, then the page answers it without
  asking anything.
- AC-043-05 — Given the callback with the right `state`, then the code is exchanged for tokens, which stay in memory:
  nothing of them is in the storage, the address or a log. A wrong `state` or an error of Hydra is said, with a button
  to start again.
- AC-043-06 — Given a logged in person, then the API client sends the token, the page shows the email and the role, and
  a 401 of the API starts the login again.
- AC-043-07 — Given a token about to expire and a remembered session, then a new one arrives in a hidden frame without
  changing the page; without a session the page goes to the login.
- AC-043-08 — Given the logout button, then the token is forgotten, the session of Hydra ends and the browser is back
  at the login.
- AC-043-09 — Given the pages of this spec, then they work with a keyboard, their fields have labels and their errors
  are announced.
- AC-043-10 — Given the image, then its pages can be framed by its own origin and by no other.
- AC-043-11 — Given the dev dependencies, the API and `make dev-web`, then a person can log in, reload and log out in a
  real browser.

## Edge cases and errors

- `/auth/login` or `/auth/consent` without a challenge start the flow again.
- A challenge that was used or is not known says so, with a button to start again.
- Only the storage of the visit holds the `state`, the code verifier and the page to return to, and they are removed
  once used.
- A return address outside the dashboard is never followed.

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-043-01 | FR-037 | `web/src/lib/auth/session.test.ts` "AC-043-01 the way to Hydra"; `web/src/routes/auth/pages.test.tsx` "AC-043-06 a logged in person" |
| AC-043-02 | FR-042 | `web/src/routes/auth/pages.test.tsx` "AC-043-02 the login form" |
| AC-043-03 | FR-042 | `web/src/routes/auth/pages.test.tsx` "AC-043-03 failures of the login" |
| AC-043-04 | FR-037 | `web/src/routes/auth/pages.test.tsx` "AC-043-04 nothing to ask" |
| AC-043-05 | NFR-007 | `web/src/lib/auth/session.test.ts` and `web/src/routes/auth/pages.test.tsx` "AC-043-05 the callback" |
| AC-043-06 | FR-044 | `web/src/routes/auth/pages.test.tsx` "AC-043-06 a logged in person" |
| AC-043-07 | FR-037 | `web/src/lib/auth/session.test.ts` "AC-043-07 renewal"; `web/src/routes/auth/pages.test.tsx` "asks the whole page for the password" |
| AC-043-08 | FR-037 | `web/src/lib/auth/session.test.ts` "AC-043-08 logout"; `web/src/routes/auth/pages.test.tsx` "AC-043-08 the logout page" |
| AC-043-09 | FR-042 | `web/src/routes/auth/pages.test.tsx` "AC-043-09 keyboard and screen readers" |
| AC-043-10 | NFR-007 | `test_ac_042_09_ac_043_10_headers_and_caching` in `tests/web/test_image.py` |
| AC-043-11 | FR-037 | manual: README "Logging in to the dashboard" (run in a headless Chromium on 2026-12-19) |

## Open questions
- None.
