# ADR-0142 — The dashboard follows the events with fetch and reads again
Status: Accepted
Date: 2026-12-20
## Context
`GET /api/v1/events` asks for a bearer token, which `EventSource` of the browser cannot send. An event only says that
something changed (ADR-0124).
## Decision
- The dashboard reads the stream with `fetch` and the token in the header, with one stream for the whole page.
- An event marks the data of the screen as old and it is read again through the REST routes, at most once a second.
- After a lost stream, or `stream.reset`, it connects again with a growing wait and reads everything again.
## Alternatives considered
The token in the address of the stream, which would end in logs; asking every few seconds without events.
## Consequences
No new dependency and no change in the API. A screen can be a second behind.
