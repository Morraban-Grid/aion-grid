# ADR-0124 — Rules of the event stream
Status: Accepted
Date: 2026-12-14
## Context
`GET /events` keeps many connections open and must not let one slow client hurt the others, nor block the
shutdown of the process.
## Decision
Each API instance has one hub with one Redis subscription. Each client has a buffer of 64 events; when it is full
the client is disconnected, never waited for. A heartbeat comment is sent every `AION_SSE_HEARTBEAT` (15 s). An
instance accepts at most `AION_SSE_MAX_CLIENTS` (1000) streams and answers 503 to the next one. There is no replay:
`Last-Event-ID` is ignored. When the subscription to Redis is lost the hub subscribes again with a wait of 100 ms
up to 5 s, and sends every client `stream.reset`. When the role is stopped the hub closes every stream, so the
server can shut down within the grace. The SSE `event` is the `type` and the `data` is the JSON of the event.
## Alternatives considered
Replaying from a buffer by `Last-Event-ID` (memory and complexity for data that REST gives back); WebSocket
(not in the design, and the headers of authentication are simpler on SSE with a fetch client).
## Consequences
A dashboard that reconnects reads the state again. The stream costs memory per client (a buffer of 64 small
events) and no database access.
