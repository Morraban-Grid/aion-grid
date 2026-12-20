# ADR-0143 — The whole system with Docker Compose and one command
Status: Accepted
Date: 2026-12-20
## Context
The first version has no Kubernetes (ADR-0140). Someone who wants to try the project should not need Go, Node or
Python, nor several terminals.
## Decision
- `make up` needs only Docker and make: it builds the images and starts everything with Docker Compose.
- The services of Aion are in the same Compose project as the dependencies of development, behind a profile, so
  `make dev-deps` stays as it is.
- The first time, an administrator `admin@aion.localhost` is made with a random password kept in `.env`, and the
  command shows both.
- Everything is for one machine: ports only on 127.0.0.1, HTTP and Hydra in development mode.
## Alternatives considered
`docker compose up` with no make, which needs one more container to write the secrets; asking the person to create
the administrator by hand; a second Compose file.
## Consequences
Development and the whole system share the data in the volumes. It is not a way to deploy in production.
