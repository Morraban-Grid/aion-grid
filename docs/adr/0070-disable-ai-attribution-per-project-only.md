# ADR-0070 — Disable AI attribution per project only
Status: Accepted
Date: 2026-12-03
## Context
Appendix B of the baseline asks to set the empty attribution keys in the project settings and also
in `~/.claude/settings.json`. The user-level file affects every project of the owner.
## Decision
Set the keys only in the project's `.claude/settings.json`. Do not change `~/.claude/settings.json`.
## Alternatives considered
Also changing the user-level settings, as the baseline says.
## Consequences
Other projects of the owner keep their own behaviour. A new machine needs no user-level setup for
this repository; the `commit-msg` hook remains the second barrier.
