# 043 — Plan

## Modules and layers touched

- `web/src/lib/auth/`: PKCE and the authorization address, the session (token in memory, renewal, logout).
- `web/src/routes/auth/`: the pages `login`, `consent`, `callback` and `logout`.
- `web/src/app`: the guard of the other pages; the email, role and logout button in the layout.
- `web/src/lib/api/client.ts`: the token and the 401.
- `web/nginx/default.conf.template`: `frame-ancestors 'self'`.

## Domain changes (entities, states, errors)

None.

## Ports (new/changed interfaces)

None.

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

Uses the routes of spec 041 and `/oauth2/auth`, `/oauth2/token` and `/oauth2/sessions/logout` of Hydra. No new route.

## Data changes (migrations)

None.

## Error handling and idempotency

- A challenge is answered once, also when React runs an effect twice.
- The renewal starts one minute before the expiry; one at a time; it gives up after 15 seconds.
- The frame only sends a message to its parent, which checks the origin and the source.

## Observability (logs, metrics, spans)

No log of the browser has a token, a code or a password.

## Test strategy

| AC | Tests |
|---|---|
| 01, 05, 07, 08 | Vitest of `lib/auth`: the addresses, the exchange, the renewal with a fake clock and frame, the storage |
| 02 to 04, 06, 09 | Vitest and Testing Library of the pages and the layout, with a stand-in of `fetch` |
| 10 | `tests/web/test_image.py` (header); AC-042-09 changes to `frame-ancestors 'self'` |
| 11 | by hand, with the steps written in the README |

## New dependencies (pinned versions and license)

None: PKCE uses the Web Crypto of the browser.

## Risks

- Web Crypto needs `localhost` or https.
- The frame depends on how Hydra and the browser treat cookies in it: same origin, so they are first-party; checked by
  hand (AC-043-11).
