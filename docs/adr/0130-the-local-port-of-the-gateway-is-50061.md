# ADR-0130 — The local port of the gateway is 50061
Status: Accepted
Date: 2026-12-18
## Context
`docs/ARCHITECTURE.md` §17 gives 50051 as the local port of the Worker Gateway gRPC. On the machine of the owner,
Windows reserves the TCP range 50000–50059, which contains 50051, and Docker cannot publish it.
## Decision
`AION_GATEWAY_GRPC_ADDR` defaults to `127.0.0.1:50061`. The Kubernetes manifests (phase 7) set it to `:50051`, where
the problem does not exist. §17 and the README say both.
## Alternatives considered
50061 everywhere (a bigger change of the base design); leaving 50051 (it does not work on this machine).
## Consequences
Local settings of the Python worker use `127.0.0.1:50061`; the cluster ones use the service on 50051.
