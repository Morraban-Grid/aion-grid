# 023 — Plan

## Modules and layers touched

`tasks/domain` (the declaration of `report.pdf`), `tasks/module.go` (the registry), `execution`
(domain, ports, app: `Report`; a new adapter `adapters/pdf`; `module.go`), `internal/shared/config`
(none new: `LoadStorage` exists), `cmd/aion` (the worker loads the storage and the handler),
`deploy/compose/run.sh`, `.env.example` and `README.md`.

## Domain changes (entities, states, errors)

- `tasks/domain.ReportPDF(defaultMaxRetries)`: runtime `go`, priority `default`, timeout 1 min, at
  most 10 min, and the JSON Schema of the payload (ADR-0106). Limits:
  - `title`: 1 to 200 characters, without line breaks;
  - `sections`: 1 to 50; each has `heading` (optional, up to 200 characters), `paragraphs` (up to 50
    texts of 1 to 5000 characters) and `table` (optional); at least one of `paragraphs` and
    `table`; no other field;
  - `table`: `columns` (1 to 8 names of 1 to 100 characters) and `rows` (up to 500 rows; each row is a
    list of texts of up to 500 characters). The schema does not compare the length of a row with
    the columns: the handler does (AC-023-06).
- `execution/domain.Report{Title, Sections}`, `Section{Heading, Paragraphs, Table}` and
  `Table{Columns, Rows}`: plain values, no behaviour except `Report.Check()` (rows with the same
  number of cells as columns), which returns a `Permanent` error.

## Ports (new/changed interfaces)

- `execution/ports.ReportRenderer`: `Render(ctx, Report) (Document, error)`, where
  `Document{Content []byte, Pages int}`. It only makes bytes and never touches the storage.
- `ObjectStorage` (spec 020) is used as is.

## Application

`execution/app.Report{Renderer, Storage}`: reads the payload (unknown field or wrong type is a
`Permanent` error), calls `Report.Check()`, renders, and puts `report.pdf` for the task with
`ObjectStorage.Put`. Returns `{"file": ref, "pages": n, "size": bytes}` and the reference in
`Result.Refs`. A storage error goes up as it is (unreachable → retried; too large → the storage
already says `InvalidInput`, which the handler turns into a `Permanent` error). The same name for
the same task means a repeat overwrites the file (AC-023-08).

## Adapters (HTTP routes, SQL queries, Redis keys, proto messages)

`execution/adapters/pdf`, with `gopdf`:

- A4, margin 20 mm, the Go Regular and Go Bold fonts embedded in the binary (they have Latin, Greek
  and Cyrillic; other characters are skipped);
- title in bold; headings; paragraphs wrapped by words, and by characters when a word is wider than
  the line (`SplitTextWithWordWrap`, then `SplitText`);
- tables: equal column widths, cell text wrapped, a row is never cut between pages, and the header
  row is drawn again at the top of each new page;
- the page number ("n / total") at the foot of each page, written when all pages exist (`SetPage`);
- the context is checked between sections and between rows, so a timeout stops the work;
- the fonts are the `TTF` variables of `golang.org/x/image/font/gofont/goregular` and `gobold`, so no
  font file is copied into the repository.

## Data changes (migrations)

None.

## API / contract changes (openapi.yaml, proto)

None: `GET /api/v1/task-types` and the submission already work from the registry.

## Configuration

No new variable. The role `worker` now calls `config.LoadStorage`; a missing or wrong value stops
it and names each variable (AC-023-09). `make run` gives `AION_S3_ENDPOINT`
(`http://localhost:8333`), `AION_S3_ACCESS_KEY` and `AION_S3_SECRET_KEY` (from the `AION_DEV_S3_*`
values of the development stack). The README says which roles need them.

## Dependencies added (exact versions, license)

| Dependency | Version | Licence | Use |
|---|---|---|---|
| `github.com/signintech/gopdf` | v0.39.0 | MIT | makes the PDF (active; `go-pdf/fpdf` is archived) |
| `github.com/phpdave11/gofpdi` | v1.0.14-0.20211212211723-1f10f9844311 | MIT | needed by gopdf, indirect |
| `github.com/pkg/errors` | v0.8.1 | BSD-2-Clause | needed by gopdf, indirect |
| `golang.org/x/image` | v0.49.0 | BSD-3-Clause | the Go fonts (`gofont/goregular`, `gobold`) |
| `github.com/ledongthuc/pdf` | v0.0.0-20261209143936-5d80f2d4399e | BSD-3-Clause | **tests only**: reads text and pages back from the PDF |

## Observability (metrics, logs, spans)

The logs of the runner are enough. The handler and the adapter log nothing, so that the content of a
report never reaches the logs; errors carry no text of the payload.

## Test plan (unit / integration / contract / E2E per AC)

| AC | Tests |
|---|---|
| 01, 02 | unit tests of the declaration with the real schema validator, and an API test (the list of task types of spec 011 gains `report.pdf`) |
| 03, 08 | integration test with SeaweedFS (as in spec 020): submit through the API, run `scheduler` and `worker`, read `report.pdf` back, check the text with `ledongthuc/pdf` and the result; run it twice for one file |
| 04 | unit tests of the adapter: a long report has several pages, each with its number, a long word stays inside the page, the header row is repeated |
| 05 | unit test of the adapter: accents, Greek and Cyrillic are read back unchanged |
| 06 | unit tests of `Report.Check()` and of the handler (permanent error, nothing stored) |
| 07 | unit tests of the handler with a fake storage (unreachable → plain error, too large → permanent) |
| 09 | unit test of the worker start without or with wrong storage settings, and a test that the other roles start without them |
| NFR | a test of the largest report that fits in 256 KiB, made well inside one minute |

## Risks and rollback

- `gopdf` has no official 1.0; the version is pinned and the adapter is the only code that imports
  it, so another library can replace it without touching the handler.
- A subset font in the PDF may make text extraction fail in some readers; the tests use one reader
  and the content of the file is checked there.
- Rollback is reverting the pull request; `report.pdf` tasks already stored would wait in their
  queue (ADR-0101) and the worker would no longer need the storage settings.
