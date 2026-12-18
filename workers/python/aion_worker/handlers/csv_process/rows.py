"""Reading and typing of the rows, one at a time."""

from __future__ import annotations

import csv
import math
import re
from collections.abc import Iterator
from dataclasses import dataclass
from datetime import date
from typing import IO, Any

from aion_worker.handlers.csv_process.spec import Column, CsvSpec
from aion_worker.sdk import PermanentError

_INT = re.compile(r"[+-]?[0-9]+")
_FLOAT = re.compile(r"[+-]?([0-9]+(\.[0-9]*)?|\.[0-9]+)([eE][+-]?[0-9]+)?")
_DATE = re.compile(r"[0-9]{4}-[0-9]{2}-[0-9]{2}")


@dataclass(frozen=True)
class Row:
    """One row: the typed values and the texts of the declared columns, or why it is invalid."""

    line: int
    values: tuple[Any, ...] = ()
    texts: tuple[str, ...] = ()
    error: str = ""


def _typed(kind: str, text: str) -> Any:
    if kind == "string":
        return text
    if kind == "int" and _INT.fullmatch(text):
        return int(text)  # ValueError above the limit of digits of Python
    if kind == "float" and _FLOAT.fullmatch(text):
        number = float(text)
        if math.isfinite(number):
            return number
    if kind == "date" and _DATE.fullmatch(text):
        return date.fromisoformat(text)
    raise ValueError


def _bad_bytes(text: str) -> bool:
    """Whether the text has a byte that was not UTF-8 (surrogateescape keeps it as a surrogate)."""
    return any("\udc80" <= char <= "\udcff" for char in text)


class Table:
    def __init__(self, file: IO[str], spec: CsvSpec) -> None:
        self._reader = csv.reader(file, delimiter=spec.delimiter)
        self._columns = spec.columns
        try:
            header = next(self._reader)
        except StopIteration:
            raise PermanentError("input: the file is empty") from None
        except csv.Error:
            raise PermanentError("line 1: the header cannot be read") from None
        if any(_bad_bytes(name) for name in header):
            raise PermanentError("line 1: the header is not valid UTF-8")
        if len(set(header)) != len(header):
            raise PermanentError("line 1: the header repeats a name")
        for column in spec.columns:
            if column.name not in header:
                raise PermanentError(f"line 1: the column {column.name} is not in the header")
        self._width = len(header)
        self._positions = [header.index(column.name) for column in spec.columns]

    def __iter__(self) -> Iterator[Row]:
        while True:
            line = self._reader.line_num + 1  # where the record starts
            try:
                record = next(self._reader)
            except StopIteration:
                return
            except csv.Error:
                yield Row(line, error="the row cannot be read")
                continue
            if record:  # a blank line is not a row
                yield self._row(line, record)

    def _row(self, line: int, record: list[str]) -> Row:
        if len(record) < self._width:
            missing = [
                column.name
                for column, position in zip(self._columns, self._positions, strict=True)
                if position >= len(record)
            ]
            where = f", column {missing[0]}" if missing else ""
            return Row(line, error=f"{where}: the row has fewer fields than the header")
        if any(_bad_bytes(text) for text in record):
            return Row(line, error="the row is not valid UTF-8")
        values: list[Any] = []
        texts = tuple(record[position] for position in self._positions)
        for column, text in zip(self._columns, texts, strict=True):
            try:
                values.append(self._value(column, text))
            except ValueError as error:
                return Row(line, error=f", column {column.name}: {error.args[0]}")
        return Row(line, tuple(values), texts)

    @staticmethod
    def _value(column: Column, text: str) -> Any:
        if text == "":
            if column.required:
                raise ValueError("a value is required")
            return None
        try:
            return _typed(column.type, text)
        except ValueError:
            raise ValueError(f"the value is not a valid {column.type}") from None


def message(row: Row) -> str:
    """The text of an invalid row: the line, the column when one is to blame, and never the value."""
    separator = "" if row.error.startswith((",", ":")) else ": "
    return f"line {row.line}{separator}{row.error}"
