# ADR-0134 — csv.process validates columns and aggregates with group_by
Status: Accepted
Date: 2026-12-18
## Context
`docs/SPEC.md` says that `csv.process` reads a CSV from SeaweedFS, validates and aggregates it, and stores a result file.
It does not say what the payload looks like, what "validate" and "aggregate" are, or what happens with a bad row.
## Decision
The payload of `csv.process` is an object without other properties:

- `input` (required): `s3://<bucket>/<key>` of an object that already exists, in the bucket of the worker
  (`AION_S3_BUCKET`). A client uploads it by its own means; there is no upload route (ADR-0103).
- `columns` (required, 1 to 50): `{name, type, required}`; `type` is `string`, `int`, `float` or `date` (`YYYY-MM-DD`);
  `required` defaults to false. Names are unique, 1 to 100 characters.
- `delimiter` (optional): one character, `,` by default. The first line of the file is the header.
- `group_by` (optional, up to 3): names of declared columns.
- `aggregations` (optional, up to 20): `{op, column, as}` with `op` in `count`, `sum`, `min`, `max`, `avg`. `count` has no
  `column`; `sum` and `avg` need an `int` or `float` column; `min` and `max` need an `int`, `float` or `date` one. `as`
  names the output column and is unique, and different from the group columns.
- `on_invalid` (optional): `fail` (default) or `skip`.

A row is invalid when a required value is empty, a value is not of its type (`float` does not accept `nan` or `inf`), or
it has fewer fields than the header. Extra columns of the file that are not declared are ignored; a declared column that
is not in the header, or a repeated name in the header, is a permanent failure. An empty value of an optional column is
null and does not count in `sum`, `min`, `max` and `avg` (`count` counts rows).

With `on_invalid` `fail` the task fails with a permanent error that names the line and the column and never the value.
With `skip` the invalid rows are left out and counted.

The result file is `result.csv`: without aggregations, the valid rows with the declared columns; with them, one row per
group (the `group_by` columns and then the `as` columns) sorted by the group, or one row when there is no `group_by`. The
result JSON has `file` (the reference), `rows_read`, `rows_valid`, `rows_invalid`, `invalid_lines` (the first 100 line
numbers) and `output_rows`. More than 100 000 groups is a permanent failure.
## Alternatives considered
Free expressions for the validation (a language to specify and to secure); the CSV inside the payload (limited to the
size of the payload); only counting rows (too little to be a useful example of a Python handler).
## Consequences
The Go side declares the schema of the payload and the Python handler checks it again, as `report.pdf` does (ADR-0106).
Other operations (joins, filters, other types) need a new spec.
