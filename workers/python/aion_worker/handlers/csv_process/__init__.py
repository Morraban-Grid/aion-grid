"""csv.process: check, aggregate and store a CSV file (spec 038, ADR-0134)."""

from __future__ import annotations

from collections.abc import Callable, Mapping

from aion_worker.config import StorageSettings
from aion_worker.handlers.csv_process.handler import process
from aion_worker.sdk import Context, HandlerRegistry, Result, Task
from aion_worker.storage import ObjectStore, Store

TASK_TYPE = "csv.process"


def install(registry: HandlerRegistry, make_store: Callable[[StorageSettings], Store] = ObjectStore) -> None:
    """Register the handler. Its storage is made when the worker starts, from the environment."""
    stores: list[Store] = []

    def start(env: Mapping[str, str]) -> None:
        stores[:] = [make_store(StorageSettings.load(env))]

    def run(task: Task, context: Context) -> Result:
        return process(task, context, stores[0])

    registry.on_start(start)
    registry.register(TASK_TYPE, run)
