"""The checks of the payload of csv.process. Errors name the field and never a value."""

from __future__ import annotations

from dataclasses import dataclass
from typing import Any

from aion_worker.sdk import PermanentError

TYPES = ("string", "int", "float", "date")
OPERATIONS = {
    "count": (),
    "sum": ("int", "float"),
    "avg": ("int", "float"),
    "min": ("int", "float", "date"),
    "max": ("int", "float", "date"),
}


@dataclass(frozen=True)
class Column:
    name: str
    type: str
    required: bool


@dataclass(frozen=True)
class Aggregation:
    op: str
    column: int | None  # the position in the declared columns
    name: str


@dataclass(frozen=True)
class CsvSpec:
    input: str
    columns: tuple[Column, ...]
    delimiter: str
    group_by: tuple[int, ...]
    aggregations: tuple[Aggregation, ...]
    skip_invalid: bool


def _wrong(field: str, message: str) -> PermanentError:
    return PermanentError(f"{field}: {message}")


def _list(payload: dict[str, Any], field: str, least: int, most: int) -> list[Any]:
    value = payload.get(field, [])
    if not isinstance(value, list) or not least <= len(value) <= most:
        raise _wrong(field, f"has to be a list of {least} to {most} items")
    return value


def _name(value: Any) -> bool:
    return isinstance(value, str) and 1 <= len(value) <= 100


def _columns(payload: dict[str, Any]) -> tuple[Column, ...]:
    columns = []
    for index, item in enumerate(_list(payload, "columns", 1, 50)):
        if (
            not isinstance(item, dict)
            or not set(item) <= {"name", "type", "required"}
            or not _name(item.get("name"))
            or item.get("type") not in TYPES
            or not isinstance(item.get("required", False), bool)
        ):
            raise _wrong(f"columns[{index}]", "needs a name, a known type and optionally required")
        columns.append(Column(item["name"], item["type"], item.get("required", False)))
    if len({column.name for column in columns}) != len(columns):
        raise _wrong("columns", "the names have to be different")
    return tuple(columns)


def _aggregation(
    item: Any, field: str, columns: tuple[Column, ...], positions: dict[str, int]
) -> Aggregation:
    if not isinstance(item, dict) or not set(item) <= {"op", "column", "as"}:
        raise _wrong(field, "needs op, as and, except for count, column")
    op = item.get("op")
    if not isinstance(op, str) or op not in OPERATIONS:
        raise _wrong(field, "op has to be count, sum, min, max or avg")
    if not _name(item.get("as")):
        raise _wrong(field, "as is required")
    if op == "count":
        if "column" in item:
            raise _wrong(field, "count has no column")
        return Aggregation(op, None, item["as"])
    column = item.get("column")
    if not isinstance(column, str) or column not in positions:
        raise _wrong(field, "column has to name a declared column")
    if columns[positions[column]].type not in OPERATIONS[op]:
        raise _wrong(field, f"{op} does not work with the type of the column")
    return Aggregation(op, positions[column], item["as"])


def parse(payload: Any) -> CsvSpec:
    if not isinstance(payload, dict):
        raise _wrong("payload", "has to be an object")
    known = {"input", "columns", "delimiter", "group_by", "aggregations", "on_invalid"}
    if not set(payload) <= known:
        raise _wrong("payload", "has unknown properties")
    source = payload.get("input")
    if not isinstance(source, str) or not source.startswith("s3://"):
        raise _wrong("input", "has to be a reference s3://<bucket>/<key>")
    columns = _columns(payload)
    positions = {column.name: index for index, column in enumerate(columns)}
    delimiter = payload.get("delimiter", ",")
    if not isinstance(delimiter, str) or len(delimiter) != 1 or delimiter in '"\r\n':
        raise _wrong("delimiter", "has to be one character, not a quote nor a line break")
    on_invalid = payload.get("on_invalid", "fail")
    if on_invalid not in ("fail", "skip"):
        raise _wrong("on_invalid", "has to be fail or skip")
    groups = _list(payload, "group_by", 0, 3)
    if not all(isinstance(name, str) and name in positions for name in groups) or len(set(groups)) != len(
        groups
    ):
        raise _wrong("group_by", "has to name different declared columns")
    aggregations: list[Aggregation] = []
    taken = set(groups)
    for index, item in enumerate(_list(payload, "aggregations", 0, 20)):
        aggregation = _aggregation(item, f"aggregations[{index}]", columns, positions)
        if aggregation.name in taken:
            raise _wrong(f"aggregations[{index}]", "as repeats a name of the output")
        taken.add(aggregation.name)
        aggregations.append(aggregation)
    return CsvSpec(
        input=source,
        columns=columns,
        delimiter=delimiter,
        group_by=tuple(positions[name] for name in groups),
        aggregations=tuple(aggregations),
        skip_invalid=on_invalid == "skip",
    )
