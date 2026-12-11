# ADR-0106 — `report.pdf` renders text and tables, and the worker needs the file storage
Status: Accepted
Date: 2026-12-11
## Context
The design names the `report.pdf` task and says that its file is stored in SeaweedFS, not what the
report contains.
## Decision
- The payload is a title and sections, each with an optional heading, paragraphs and one optional
  table. No charts or images.
- The file is `report.pdf` of the task, so repeating an attempt replaces it (ADR-0103).
- The text can use Latin, Greek and Cyrillic letters. Other characters, such as emoji or Chinese,
  are not drawn.
- From this task on, `aion worker` needs the settings of the file storage to start.
## Alternatives considered
Only a title and text; charts and stored images; a worker that starts without storage and leaves
the reports waiting.
## Consequences
A client sees the reference of the report but cannot download it through Aion yet (ADR-0103).
