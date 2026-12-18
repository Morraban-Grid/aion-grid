import csv
import io
import json
import threading
from pathlib import Path
from typing import Any

import pytest

from aion_worker import Cancelled, Context, HandlerRegistry, PermanentError, Task
from aion_worker.config import StorageSettings
from aion_worker.handlers import csv_process
from aion_worker.handlers.csv_process.handler import process
from aion_worker.handlers.storage_hook import StorageHook

TASK = "01890000-0000-7000-8000-000000000001"
COLUMNS = [
    {"name": "city", "type": "string", "required": True},
    {"name": "amount", "type": "int"},
    {"name": "price", "type": "float"},
    {"name": "day", "type": "date"},
]


class Store:
    def __init__(self, content: bytes) -> None:
        self.content = content
        self.output: bytes | None = None
        self.content_type = ""

    def download(self, reference: str, path: Path) -> None:
        path.write_bytes(self.content)

    def put(self, task_id: str, name: str, content_type: str, path: Path) -> str:
        self.output, self.content_type = path.read_bytes(), content_type
        return f"s3://aion-files/{task_id}/{name}"


def run(content: str | bytes, context: Context | None = None, **payload: Any) -> tuple[Any, list[list[str]]]:
    store = Store(content.encode() if isinstance(content, str) else content)
    task = Task(TASK, "csv.process", {"input": "s3://aion-files/in", "columns": COLUMNS, **payload}, 1)
    result = process(task, context or Context(threading.Event()), store)
    assert store.output is not None
    assert result.refs == (f"s3://aion-files/{TASK}/result.csv",)
    assert result.json["file"] == result.refs[0]
    assert store.content_type == "text/csv"
    return result.json, list(csv.reader(io.StringIO(store.output.decode(), newline="")))


def fails(content: str | bytes, **payload: Any) -> str:
    store = Store(content.encode() if isinstance(content, str) else content)
    task = Task(TASK, "csv.process", {"input": "s3://aion-files/in", "columns": COLUMNS, **payload}, 1)
    with pytest.raises(PermanentError) as error:
        process(task, Context(threading.Event()), store)
    assert store.output is None
    return str(error.value)


HEADER = "city,amount,price,day\n"


def agg(op: str, name: str, column: str | None = None) -> dict[str, str]:
    return {"op": op, "as": name} | ({"column": column} if column else {})


# AC-038-03
@pytest.mark.parametrize(
    ("field", "payload"),
    [
        ("payload", {"extra": 1}),
        ("input", {"input": "http://x"}),
        ("columns", {"columns": []}),
        ("columns", {"columns": [{"name": "a", "type": "int"}] * 2}),
        ("columns[0]", {"columns": [{"name": "a", "type": "bool"}]}),
        ("columns[0]", {"columns": [{"name": "", "type": "int"}]}),
        ("columns[0]", {"columns": [{"name": "a", "type": "int", "required": "yes"}]}),
        ("delimiter", {"delimiter": '"'}),
        ("on_invalid", {"on_invalid": "no"}),
        ("group_by", {"group_by": ["nope"]}),
        ("group_by", {"group_by": ["city", "city"]}),
        ("aggregations[0]", {"aggregations": [agg("median", "x", "amount")]}),
        ("aggregations[0]", {"aggregations": [agg("count", "x", "amount")]}),
        ("aggregations[0]", {"aggregations": [agg("sum", "x")]}),
        ("aggregations[0]", {"aggregations": [agg("sum", "x", "nope")]}),
        ("aggregations[0]", {"aggregations": [agg("sum", "x", "day")]}),
        ("aggregations[0]", {"aggregations": [agg("min", "x", "city")]}),
        ("aggregations[1]", {"aggregations": [agg("count", "x"), agg("count", "x")]}),
        ("aggregations[0]", {"group_by": ["city"], "aggregations": [agg("count", "city")]}),
    ],
)
def test_ac_038_03_a_payload_that_is_wrong_names_the_field(field: str, payload: dict[str, Any]) -> None:
    assert fails(HEADER, **payload).startswith(f"{field}: ")


# AC-038-03
def test_ac_038_03_a_payload_that_is_not_an_object_is_permanent() -> None:
    with pytest.raises(PermanentError):
        process(Task(TASK, "csv.process", None, 1), Context(threading.Event()), Store(b""))


# AC-038-05
def test_ac_038_05_the_header_is_read_with_the_delimiter_a_bom_and_quotes() -> None:
    content = '\ufeffday;extra;price;amount;city\n2026-01-02;z;1.5;3;"a;b\nc"\n'
    summary, out = run(content.encode(), delimiter=";")
    assert out == [["city", "amount", "price", "day"], ["a;b\nc", "3", "1.5", "2026-01-02"]]
    assert summary["rows_read"] == 1


# AC-038-05
@pytest.mark.parametrize(
    "content", ["", "city,amount,price\n", "city,amount,price,day,city\n", b"ci\xffty\n"]
)
def test_ac_038_05_a_header_that_does_not_fit_is_permanent(content: str | bytes) -> None:
    fails(content)


# AC-038-06
@pytest.mark.parametrize(
    ("row", "column"),
    [
        (",1,1,2026-01-01", "city"),
        ("a,1.5,1,2026-01-01", "amount"),
        ("a,1_000,1,2026-01-01", "amount"),
        ("a, 1,1,2026-01-01", "amount"),
        ("a," + "9" * 5000 + ",1,2026-01-01", "amount"),
        ("a,1,nan,2026-01-01", "price"),
        ("a,1,1e999,2026-01-01", "price"),
        ("a,1,1,20260101", "day"),
        ("a,1,1,2026-02-30", "day"),
        ("a,1,1", "day"),
    ],
)
def test_ac_038_06_a_value_that_is_not_of_its_type_is_invalid(row: str, column: str) -> None:
    message = fails(HEADER + row + "\n")
    assert message.startswith(f"line 2, column {column}: ")
    assert "999" not in message


# AC-038-06
def test_ac_038_06_an_empty_optional_value_is_null_and_blank_lines_are_ignored() -> None:
    summary, out = run(HEADER + "a,,,\n\nb,-2,+.5e1,\n")
    assert out[1:] == [["a", "", "", ""], ["b", "-2", "+.5e1", ""]]
    assert summary["rows_read"] == 2


# AC-038-07
def test_ac_038_07_skip_counts_the_invalid_rows_and_keeps_100_lines() -> None:
    content = HEADER + 'a,1,1,\n"two\nlines",x,1,\n' + "b,x,1,\n" * 150
    summary, out = run(content, on_invalid="skip")
    assert (summary["rows_read"], summary["rows_valid"], summary["rows_invalid"]) == (152, 1, 151)
    assert summary["invalid_lines"][:3] == [3, 5, 6]
    assert len(summary["invalid_lines"]) == 100
    assert summary["output_rows"] == 1
    assert len(out) == 2


# AC-038-07
def test_ac_038_07_bytes_and_long_fields_that_cannot_be_read_are_invalid_rows() -> None:
    content = HEADER.encode() + b"a\xff,1,1,\n" + b"x" * 200_000 + b",1,1,\nb,2,1,\n"
    summary, out = run(content, on_invalid="skip")
    assert summary["invalid_lines"] == [2, 3]
    assert out[1:] == [["b", "2", "1", ""]]
    assert fails(content).startswith("line 2")


SALES = HEADER + ("lima,2,1.5,2026-01-02\ncusco,5,,2026-03-01\nlima,4,0.5,2026-01-01\ncusco,,2.0,\nlima,,,\n")
ALL = [
    agg("count", "n"),
    agg("sum", "total", "amount"),
    agg("avg", "mean", "amount"),
    agg("min", "cheap", "price"),
    agg("max", "last", "day"),
    agg("min", "low", "amount"),
]


# AC-038-08
def test_ac_038_08_groups_are_aggregated_and_sorted() -> None:
    summary, out = run(SALES, group_by=["city"], aggregations=ALL)
    assert out == [
        ["city", "n", "total", "mean", "cheap", "last", "low"],
        ["cusco", "2", "5", "5.0", "2.0", "2026-03-01", "5"],
        ["lima", "3", "6", "3.0", "0.5", "2026-01-02", "2"],
    ]
    assert summary["output_rows"] == 2


# AC-038-08
def test_ac_038_08_without_group_by_there_is_one_row_and_null_groups_sort_first() -> None:
    assert run(SALES, aggregations=ALL[:2])[1] == [["n", "total"], ["5", "11"]]
    _, out = run(SALES, group_by=["amount"], aggregations=ALL[:1])
    assert [row[0] for row in out[1:]] == ["", "2", "4", "5"]


# AC-038-08
def test_ac_038_08_a_file_with_only_the_header() -> None:
    assert run(HEADER, aggregations=ALL[:3])[1] == [["n", "total", "mean"], ["0", "", ""]]
    assert run(HEADER, group_by=["city"], aggregations=ALL[:1])[1] == [["city", "n"]]


# AC-038-08
def test_ac_038_08_sums_that_cannot_be_stored_and_too_many_groups_are_permanent(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    huge = HEADER + f"a,{2**63 - 1},1e308,\na,1,1e308,\n"
    assert "total" in fails(huge, aggregations=[agg("sum", "total", "amount")])
    assert "total" in fails(huge, aggregations=[agg("sum", "total", "price")])
    monkeypatch.setattr("aion_worker.handlers.csv_process.aggregate.MAX_GROUPS", 2)
    rows = HEADER + "a,1,1,\nb,1,1,\nc,1,1,\n"
    assert "groups" in fails(rows, group_by=["city"], aggregations=ALL[:1])


# AC-038-09
def test_ac_038_09_without_aggregations_the_valid_rows_have_the_declared_columns() -> None:
    columns = [{"name": "amount", "type": "int"}, {"name": "city", "type": "string"}]
    _, out = run(SALES, columns=columns, group_by=["city"])
    assert out[0] == ["amount", "city"]
    assert out[1:3] == [["2", "lima"], ["5", "cusco"]]


class Counting(threading.Event):
    def __init__(self, after: int) -> None:
        super().__init__()
        self.calls, self.after = 0, after

    def is_set(self) -> bool:
        self.calls += 1
        return self.calls > self.after


# AC-038-11
def test_ac_038_11_a_cancel_stops_the_reading_and_stores_nothing() -> None:
    store = Store((HEADER + "a,1,1,\n" * 5000).encode())
    cancelled = Counting(after=2)
    task = Task(TASK, "csv.process", {"input": "s3://aion-files/in", "columns": COLUMNS}, 1)
    with pytest.raises(Cancelled):
        process(task, Context(cancelled), store)
    assert cancelled.calls == 3
    assert store.output is None


# AC-038-14
def test_ac_038_14_the_log_has_counts_and_no_values() -> None:
    entries: list[tuple[str, dict[str, Any]]] = []
    context = Context(threading.Event(), log=lambda msg, **fields: entries.append((msg, fields)))
    run(HEADER + "secret-city,1,1,\nb,secret,1,\n", context=context, on_invalid="skip")
    assert entries == [("csv processed", {"rows_read": 2, "rows_invalid": 1, "output_rows": 1})]
    assert "secret" not in json.dumps(entries)


# AC-038-12
def test_ac_038_12_the_module_registers_the_type_and_reads_its_settings_at_start() -> None:
    registry = HandlerRegistry()
    made: list[Any] = []

    def make(settings: StorageSettings) -> Store:
        made.append(settings)
        return Store(HEADER.encode())

    csv_process.install(registry, StorageHook(registry, make))
    assert registry.types() == ["csv.process"]
    registry.start({"AION_S3_ENDPOINT": "http://h:1", "AION_S3_ACCESS_KEY": "a", "AION_S3_SECRET_KEY": "s"})
    function = registry.get("csv.process")
    assert function is not None and len(made) == 1
    task = Task(TASK, "csv.process", {"input": "s3://aion-files/in", "columns": COLUMNS}, 1)
    assert function(task, Context(threading.Event())).json["rows_read"] == 0
