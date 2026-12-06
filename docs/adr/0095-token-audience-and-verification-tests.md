# ADR-0095 — Tokens must be for `aion-api`; verification is tested with a fake issuer
Status: Accepted
Date: 2026-12-06
## Context
Spec 014 verifies the access tokens of Ory Hydra. Hydra puts an audience (`aud`) in a token only
when the client asks for it. Testing against a real Hydra cannot produce expired, tampered or
foreign tokens, and would make CI slower and more fragile.
## Decision
- A token is accepted only when its audience includes the configured value, `aion-api` by
  default. Clients ask for it with the `audience` parameter when they get their token.
- Unit and integration tests sign their own tokens with generated keys and serve them from an
  in-process JWKS endpoint. A test against the real Hydra belongs to `make e2e`.
## Alternatives considered
Not checking the audience; running a Hydra container in the integration tests.
## Consequences
A token taken for another service is refused. Every client has to ask for the audience, which the
README must say.
