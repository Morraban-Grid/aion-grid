"""The flow of csv.process: check, download, read, aggregate, upload."""

from __future__ import annotations

import csv
import tempfile
from pathlib import Path

from aion_worker.handlers.csv_process.aggregate import Groups
from aion_worker.handlers.csv_process.rows import Table, message
from aion_worker.handlers.csv_process.spec import CsvSpec, parse
from aion_worker.sdk import Context, PermanentError, Result, Task
from aion_worker.storage import Store

_CHECK_EVERY = 1000
_INVALID_LINES = 100
_OUTPUT = "result.csv"


def process(task: Task, context: Context, store: Store) -> Result:
    spec = parse(task.payload)
    context.raise_if_cancelled()
    with tempfile.TemporaryDirectory(prefix="aion-csv-") as folder:
        source, target = Path(folder) / "input.csv", Path(folder) / _OUTPUT
        store.download(spec.input, source)
        summary = _transform(spec, context, source, target)
        context.raise_if_cancelled()
        reference = store.put(task.id, _OUTPUT, "text/csv", target)
    context.info(
        "csv processed",
        rows_read=summary["rows_read"],
        rows_invalid=summary["rows_invalid"],
        output_rows=summary["output_rows"],
    )
    return Result({"file": reference, **summary}, refs=(reference,))


def _transform(spec: CsvSpec, context: Context, source: Path, target: Path) -> dict[str, object]:
    read = valid = invalid = 0
    lines: list[int] = []
    # surrogateescape keeps a bad byte in its field, so that it spoils only its own row.
    with (
        source.open(encoding="utf-8-sig", errors="surrogateescape", newline="") as file,
        target.open("w", encoding="utf-8", newline="") as output,
    ):
        table = Table(file, spec)
        writer = csv.writer(output)
        groups = Groups(spec) if spec.aggregations else None
        if groups is None:
            writer.writerow([column.name for column in spec.columns])
        for row in table:
            read += 1
            if read % _CHECK_EVERY == 0:
                context.raise_if_cancelled()
            if row.error:
                if not spec.skip_invalid:
                    raise PermanentError(message(row))
                invalid += 1
                if len(lines) < _INVALID_LINES:
                    lines.append(row.line)
                continue
            valid += 1
            if groups is None:
                writer.writerow(row.texts)
            else:
                groups.add(row.values)
        written = valid
        if groups is not None:
            writer.writerow(groups.header())
            rows = groups.rows()
            writer.writerows(rows)
            written = len(rows)
    return {
        "rows_read": read,
        "rows_valid": valid,
        "rows_invalid": invalid,
        "invalid_lines": lines,
        "output_rows": written,
    }
