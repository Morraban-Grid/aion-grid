# 001 — Docs bootstrap

Status: Done
Phase: 0 · Requirements: none (project process) · ADRs: ADR-0056

## Context and goal

The whole design lives in one file, `AION-GRID-DESIGN.md`. This feature splits it into the
documentation layout of §0, so that each later spec can load only the context it needs.
Content is copied verbatim: no rewriting and no new decisions.

## Scope

In scope:

- Create every target file listed in the §0 table.
- Move `AION-GRID-DESIGN.md` to `docs/AION-GRID-DESIGN.md`, unchanged (frozen baseline).
- An automated check that verifies the acceptance criteria below.

Out of scope:

- Activating or testing the Git hook, and editing `~/.claude/settings.json` (spec 003).
- `README.md`, `LICENSE`, `Makefile`, `.env.example`, Go module (spec 002).
- Running the check in CI (spec 004).
- Fixing gaps or inconsistencies found in the design. Those are resolved through ADRs.

## User stories

- As the project owner, I want the design split by topic, so that each document is easy to find and review.
- As Claude Code, I want `CLAUDE.md` and focused documents, so that I work with the right context for each spec.

## Copy rules

1. A copied section runs from its `## N.` heading to the line before the next `## ` heading,
   without the trailing `---` separator. Headings keep their original numbers.
2. A file with several sections contains them in ascending order, separated by one blank line.
   No titles, introductions or links are added.
3. Appendix files (`CLAUDE.md`, `.claude/settings.json`, `.githooks/commit-msg`) contain only the
   inside of the corresponding fenced code block.
4. Each template file contains only the inside of its fenced code block in §20.3 to §20.6.
5. Cross references such as "§7" stay as written.
6. The table of contents, §0 and the Glossary are not copied elsewhere; they remain in the baseline.

## ADR rules

One file per row of the §21 table, `docs/adr/NNNN-<slug>.md`, following the §20.6 template:

| Template field | Value |
|---|---|
| Title | `ADR-NNNN — <Decision column>` |
| Status | `Accepted` |
| Date | `2026-12-02` |
| Context | "Rationale (short)" column |
| Decision | "Decision" column |
| Alternatives considered | "Rejected alternatives" column (`—` stays `—`) |
| Consequences | `Not recorded in the baseline.` |

`<slug>` is the "Decision" column in lowercase, with every run of characters other than `a-z` and
`0-9` replaced by one hyphen, and no leading or trailing hyphen.
Example: `0006-modular-monolith.md`.

## Acceptance criteria

- AC-001-01 — Given the baseline, when the bootstrap is done, then every target file of the §0 table exists, including the four templates.
- AC-001-02 — Given the original design file, when it is moved to `docs/AION-GRID-DESIGN.md`, then its content is byte-for-byte identical and it no longer exists at the repository root.
- AC-001-03 — Given the §0 mapping, when `docs/constitution.md`, `SPEC.md`, `ARCHITECTURE.md`, `TESTING.md`, `CONTRIBUTING.md` and `ROADMAP.md` are compared with the baseline, then each one is exactly the listed sections, according to the copy rules. This is a one-time check: these documents may change later through ADRs.
- AC-001-04 — Given Appendices A and B, when `CLAUDE.md`, `.claude/settings.json` and `.githooks/commit-msg` are compared with their code blocks, then they are identical, and `settings.json` is valid JSON.
- AC-001-05 — Given §20.3 to §20.6, when the template files are compared with their code blocks, then they are identical.
- AC-001-06 — Given the §21 table, when `docs/adr/` is listed, then there is exactly one ADR per row, numbered 0001 to 0069, with name and content according to the ADR rules. Later ADRs (0070 onwards) are allowed, and an original one may be marked as superseded.

## Edge cases and errors

- §1 appears in both `constitution.md` and `SPEC.md`. This duplication is intended by §0.
- Fenced blocks with four backticks (Appendix A) contain three-backtick sequences or inline backticks; extraction must respect the outer fence.
- Headings inside fenced code blocks (templates, `CLAUDE.md`) must not be treated as section boundaries.
- Escaped or inline `|` and backticks in §21 cells must be preserved.
- `AION-GRID-DESIGN.md` contains non-ASCII characters; files are written as UTF-8 with LF line endings.

## Non-functional notes

- The check needs no network access and no paid or third-party tooling.
- No AI attribution in commits or files.

## Traceability

| AC | Requirement | Test(s) |
|---|---|---|
| AC-001-01 | §0 | `test_ac_001_01_target_files_exist` |
| AC-001-02 | §0 | `test_ac_001_02_baseline_unchanged` |
| AC-001-03 | §0 | `test_ac_001_03_documents_match_sections` |
| AC-001-04 | §0, Appendices A and B | `test_ac_001_04_appendix_files_match` |
| AC-001-05 | §0, §20 | `test_ac_001_05_templates_match` |
| AC-001-06 | §0, §21 | `test_ac_001_06_adrs_match_index` |

## Open questions

None.
