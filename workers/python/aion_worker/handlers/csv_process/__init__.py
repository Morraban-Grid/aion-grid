"""csv.process: check, aggregate and store a CSV file (spec 038, ADR-0134)."""

from __future__ import annotations

from aion_worker.handlers.csv_process.handler import process
from aion_worker.handlers.storage_hook import StorageHook
from aion_worker.sdk import Context, HandlerRegistry, Result, Task

TASK_TYPE = "csv.process"


def install(registry: HandlerRegistry, storage: StorageHook) -> None:
    """Register the handler; it uses the storage of the hook."""

    def run(task: Task, context: Context) -> Result:
        return process(task, context, storage.store)

    registry.register(TASK_TYPE, run)
