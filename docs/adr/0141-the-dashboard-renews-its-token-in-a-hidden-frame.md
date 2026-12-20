# ADR-0141 — The dashboard renews its token in a hidden frame
Status: Accepted
Date: 2026-12-19
## Context
The token of a user lasts 15 minutes, lives only in memory and comes without a refresh token (ADR-0138). The session
that Hydra remembers for 8 hours has to give new ones without the person noticing.
## Decision
- Before the token expires, the dashboard runs the same authorization flow in a hidden frame of its own origin.
- The security header changes from `frame-ancestors 'none'` to `frame-ancestors 'self'`: only the dashboard can frame
  itself.
- When Hydra asks for the password again, the frame does not show the form: the dashboard sends the whole page there.
## Alternatives considered
Sending the whole page to Hydra every time, which interrupts the person; a refresh token in the browser.
## Consequences
Reloading the page asks Hydra for a token again, without a password while the session lasts.
