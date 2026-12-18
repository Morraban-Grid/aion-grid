"""count, sum, min, max and avg by group, with null values left out."""

from __future__ import annotations

import math
from typing import Any

from aion_worker.handlers.csv_process.spec import CsvSpec
from aion_worker.sdk import PermanentError

MAX_GROUPS = 100_000
_INT64 = 2**63


class _Cell:
    __slots__ = ("count", "value")

    def __init__(self) -> None:
        self.count = 0
        self.value: Any = None

    def add(self, op: str, value: Any) -> None:
        self.count += 1
        if self.value is None:
            self.value = value
        elif op == "min":
            self.value = min(self.value, value)
        elif op == "max":
            self.value = max(self.value, value)
        else:
            self.value += value


def _order(key: tuple[Any, ...]) -> tuple[tuple[bool, Any], ...]:
    """Null sorts first and is never compared with a value."""
    return tuple((value is not None, 0 if value is None else value) for value in key)


class Groups:
    def __init__(self, spec: CsvSpec) -> None:
        self._spec = spec
        self._groups: dict[tuple[Any, ...], tuple[int, list[_Cell]]] = {}
        if not spec.group_by:
            self._groups[()] = self._new()

    def _new(self) -> tuple[int, list[_Cell]]:
        return 0, [_Cell() for _ in self._spec.aggregations]

    def add(self, values: tuple[Any, ...]) -> None:
        key = tuple(values[position] for position in self._spec.group_by)
        found = self._groups.get(key)
        if found is None:
            if len(self._groups) >= MAX_GROUPS:
                raise PermanentError(f"group_by: the file has more than {MAX_GROUPS} groups")
            found = self._new()
        rows, cells = found
        for aggregation, cell in zip(self._spec.aggregations, cells, strict=True):
            if aggregation.column is not None and values[aggregation.column] is not None:
                try:
                    cell.add(aggregation.op, values[aggregation.column])
                except OverflowError:
                    raise self._too_big(aggregation.name) from None
        self._groups[key] = rows + 1, cells

    def __len__(self) -> int:
        return len(self._groups)

    def header(self) -> list[str]:
        names = [self._spec.columns[position].name for position in self._spec.group_by]
        return names + [aggregation.name for aggregation in self._spec.aggregations]

    def rows(self) -> list[list[Any]]:
        out = []
        for key in sorted(self._groups, key=_order):
            count, cells = self._groups[key]
            results = [
                count if aggregation.op == "count" else self._result(aggregation.op, aggregation.name, cell)
                for aggregation, cell in zip(self._spec.aggregations, cells, strict=True)
            ]
            out.append([*key, *results])
        return out

    def _result(self, op: str, name: str, cell: _Cell) -> Any:
        value = cell.value
        if value is None:
            return None
        try:
            if op == "avg":
                value = value / cell.count
            if isinstance(value, float) and not math.isfinite(value):
                raise OverflowError
        except OverflowError:
            raise self._too_big(name) from None
        if op == "sum" and isinstance(value, int) and not -_INT64 <= value < _INT64:
            raise self._too_big(name)
        return value

    @staticmethod
    def _too_big(name: str) -> PermanentError:
        return PermanentError(f"aggregations: the result {name} is too big to be stored")
