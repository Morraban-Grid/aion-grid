# 023 — Handler `report.pdf`
Status: Draft
Phase: 2 · Requirements: FR-009, FR-010, FR-017, FR-021 · ADRs: ADR-0103, ADR-0104, ADR-0106

## Context and goal

`report.pdf` is one of the task types of version 1: it makes a PDF from the data of its payload and
keeps it in SeaweedFS (spec 020). This feature declares the type and adds its handler to
`aion worker`, which is the first one to use the file storage.

## Scope

In scope:

- The type `report.pdf`: runtime `go`, priority `default`, timeout 1 min by default and 10 min at
  most, the default retries of the system.
- Its handler: a PDF on A4 pages with a title, sections with paragraphs and tables, and page numbers.
- The file storage in the role `worker`.

Out of scope:

- Charts, images, templates, colours or page settings chosen by the client.
- Downloading the file through Aion (ADR-0103).

## User stories

- As a client, I want to ask for a report with my data and find its file when the task ends.

## Acceptance criteria

- AC-023-01 — Given a client, when it lists the task types, then `report.pdf` is there with its schema, runtime, priority, timeouts and retries.
- AC-023-02 — Given a payload without `title` or `sections`, with no section or more than 50, with a section that has neither paragraphs nor a table, with more than 8 columns or 500 rows in a table, with a text over its limit or with an unknown field, when it is submitted, then it is refused.
- AC-023-03 — Given a valid task, when it runs, then the storage holds a PDF at `s3://<bucket>/<task_id>/report.pdf` with the title, headings, paragraphs and tables of the payload, and the task is `succeeded` with `{"file": "<reference>", "pages": n, "size": bytes}` and that reference in `result_refs`.
- AC-023-04 — Given more content than a page holds, then it goes on in further pages, each with its number, long words and cells are wrapped inside the page, and the header row of a table is repeated.
- AC-023-05 — Given text with accents, Greek or Cyrillic letters, then it is written as given.
- AC-023-06 — Given a table with a row whose cells are not as many as its columns, then the task is `failed` without retries.
- AC-023-07 — Given the storage cannot be reached, then the attempt is a retryable failure; given a PDF larger than `AION_MAX_FILE`, then the task is `failed` without retries.
- AC-023-08 — Given two attempts of one task, then there is one file, the last one.
- AC-023-09 — Given missing or wrong storage settings, then `aion worker` does not start and names each variable; the other roles do not need them.

## Edge cases and errors

- A payload that reaches the handler and is not valid is a permanent error.
- Characters that the font does not have are not drawn (ADR-0106).
- The logs and `last_error` do not carry the content of the report.

## Non-functional notes

- The largest report that fits in a payload of 256 KiB is made within the default timeout.

## Traceability
| AC | Requirement | Test(s) |
|---|---|---|
| AC-023-01 | FR-010 | `TestAC_023_01_Declaration` |
| AC-023-02 | FR-010 | `TestAC_023_02_Payload`, `TestReportCheck`, `TestReportBadPayloadIsPermanent` |
| AC-023-03 | FR-009 | `TestRenderSmallReport`, `TestReportStoresThePDF`, `TestAC_023_ReportFromTheAPIToTheStorage` |
| AC-023-04 | FR-017 | `TestRenderSeveralPages`, `TestRenderWrapsLongWords` |
| AC-023-05 | FR-017 | `TestRenderUnicode`, `TestRenderSkipsMissingGlyphs` |
| AC-023-06 | FR-021 | `TestReportCheck`, `TestReportBadPayloadIsPermanent` |
| AC-023-07 | FR-021 | `TestReportStorageFailures`, `TestAC_023_07_FileTooLarge` |
| AC-023-08 | FR-009 | `TestReportStoresThePDF` |
| AC-023-09 | FR-017 | `TestAC_023_09_WorkerNeedsTheStorage`, `TestAC_023_09_OtherRolesDoNotNeedTheStorage` |

## Open questions
- None.
