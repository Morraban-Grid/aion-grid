# ADR-0145 — The release 1.0.0 and its README
Status: Accepted
Date: 2026-12-20
## Context
The last step to 1.0 (ADR-0140) publishes the version and presents the project. release-please proposes 0.2.0 in an
open pull request, and the README is a technical reference of 494 lines.
## Decision
- The version is `1.0.0`, forced with `release-as` in the release-please configuration; the open pull request for
  0.2.0 is closed. release-please opens the pull request "release 1.0.0"; merging it creates the tag and the GitHub
  release. The owner decides when to merge it.
- The README becomes a short front page: what it is, a diagram, a demo with commands and screenshots, what 1.0
  includes and what it does not, and the commands. The current reference moves whole to `docs/REFERENCE.md`.
- The README claims only what a test or a check of the repository shows. The NFRs that were not measured, Kubernetes,
  traces, central logs and load tests are listed as not in 1.0.
- The diagram is Mermaid in Markdown; the screenshots are made with the real system and kept in `docs/images/`.
## Alternatives considered
A tag made by hand; an animated GIF; one long README.
## Consequences
The `release-as` line is removed after 1.0.0 so that the next versions follow the commits again.
