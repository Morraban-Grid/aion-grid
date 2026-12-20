# ADR-0139 — One origin for the dashboard, and its themes
Status: Accepted
Date: 2026-12-18
## Context
The dashboard is a single-page application that calls the API and the public endpoints of Hydra. The design serves it
with nginx as a static server and reverse proxy, but does not say which calls go through it, nor how it looks.
## Decision
- The browser sees one origin. nginx in the image, and the Vite server in development, forward `/api` to the API and
  `/oauth2`, `/.well-known` and `/userinfo` to the public port of Hydra. No CORS is configured anywhere.
- The issuer of Hydra is therefore the address of the dashboard, `http://localhost:5173` in development. The API still
  reads the keys from Hydra itself (`http://localhost:4444`), so that it does not depend on the dashboard.
- The dashboard has a light and a dark theme. It follows the preference of the system until the person picks one, which
  the browser remembers.
## Alternatives considered
Calling Hydra on its own address with CORS; one theme only.
## Consequences
Machine clients still ask Hydra directly for tokens, which now carry the new issuer: an `AION_AUTH_ISSUER` set by hand
has to change. In Kubernetes the same paths are routed to the same services (spec 057).
