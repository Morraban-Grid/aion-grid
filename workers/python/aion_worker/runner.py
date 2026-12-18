"""Runs the assignments in a thread pool and turns what a handler does into a Result (ADR-0131)."""

from __future__ import annotations

import json
import threading
from collections.abc import Callable
from concurrent.futures import ThreadPoolExecutor
from datetime import UTC, datetime
from functools import partial
from typing import Any

from aion_worker.gen.aion.worker.v1 import worker_pb2 as pb
from aion_worker.log import StructuredLogger
from aion_worker.sdk import Cancelled, Context, HandlerRegistry, PermanentError, Result, Task

MAX_ERROR_BYTES = 4096

_OUTCOMES = {
    pb.Result.OUTCOME_SUCCESS: "success",
    pb.Result.OUTCOME_RETRYABLE_ERROR: "retryable_error",
    pb.Result.OUTCOME_PERMANENT_ERROR: "permanent_error",
    pb.Result.OUTCOME_CANCELLED: "cancelled",
}


def error_text(text: str) -> str:
    """What PostgreSQL can store of an error text: valid UTF-8 without NUL, up to 4 KiB."""
    data = text.replace("\x00", "").encode("utf-8", "ignore")[:MAX_ERROR_BYTES]
    return data.decode("utf-8", "ignore")  # a character cut in the middle is dropped


class _Running:
    def __init__(self, cancelled: threading.Event, generation: int) -> None:
        self.cancelled = cancelled
        self.generation = generation


class Runner:
    def __init__(self, registry: HandlerRegistry, concurrency: int, log: StructuredLogger) -> None:
        self._registry = registry
        self._concurrency = concurrency
        self._log = log
        self._pool = ThreadPoolExecutor(max_workers=concurrency, thread_name_prefix="handler")
        self._cond = threading.Condition()
        self._calls: dict[str, _Running] = {}
        self._count = 0
        self._send: Callable[[pb.WorkerMessage], None] | None = None
        self._generation = 0

    # The session.
    def attach(self, send: Callable[[pb.WorkerMessage], None]) -> None:
        with self._cond:
            self._send = send

    def detach(self) -> None:
        """The stream is gone: the handlers are told to stop and their results are dropped."""
        with self._cond:
            self._send = None
            self._generation += 1
        self.cancel_all()

    def close(self) -> None:
        self._pool.shutdown(wait=False, cancel_futures=True)

    # What the worker asks.
    def running(self) -> int:
        with self._cond:
            return self._count

    def wait_idle(self, timeout: float) -> bool:
        with self._cond:
            return self._cond.wait_for(lambda: self._count == 0, timeout)

    def cancel(self, task_id: str) -> None:
        with self._cond:
            call = self._calls.get(task_id)
        if call is not None:
            call.cancelled.set()
            self._log.info("cancel received", task_id=task_id)

    def cancel_all(self) -> None:
        with self._cond:
            calls = list(self._calls.values())
        for call in calls:
            call.cancelled.set()

    def assign(self, assignment: pb.Assignment) -> None:
        task_id = assignment.task_id
        function = self._registry.get(assignment.type)
        if function is None:
            self._reply(
                task_id, pb.Result.OUTCOME_PERMANENT_ERROR, f"no handler for the type {assignment.type}"
            )
            return
        try:
            payload: Any = json.loads(assignment.payload_json) if assignment.payload_json else None
        except ValueError:
            self._reply(task_id, pb.Result.OUTCOME_PERMANENT_ERROR, "the payload is not valid JSON")
            return
        with self._cond:
            if task_id in self._calls:
                self._log.debug("assignment ignored: it runs already", task_id=task_id)
                return
            if self._count >= self._concurrency:
                busy = True
            else:
                busy = False
                call = _Running(threading.Event(), self._generation)
                self._calls[task_id] = call
                self._count += 1
        if busy:
            self._reply(task_id, pb.Result.OUTCOME_RETRYABLE_ERROR, "the worker has no free slot")
            return
        deadline = (
            datetime.fromtimestamp(assignment.deadline_unix_ms / 1000, UTC)
            if assignment.deadline_unix_ms > 0
            else None
        )
        task = Task(
            id=task_id,
            type=assignment.type,
            payload=payload,
            attempt=assignment.attempt,
            deadline=deadline,
            trace_context=dict(assignment.trace_context),
        )
        self._log.info("assignment started", task_id=task_id, type=task.type, attempt=task.attempt)
        self._pool.submit(
            self._run,
            function,
            task,
            Context(call.cancelled, deadline, log=partial(self._log.info, task_id=task.id)),
            call,
        )

    # The thread of a handler.
    def _run(
        self, function: Callable[[Task, Context], Any], task: Task, context: Context, call: _Running
    ) -> None:
        try:
            result = self._call(function, task, context)
            self._deliver(call, result)
            self._log.info("assignment finished", task_id=task.id, outcome=_OUTCOMES[result.result.outcome])
        finally:
            with self._cond:
                self._calls.pop(task.id, None)
                self._count -= 1
                self._cond.notify_all()

    def _call(
        self, function: Callable[[Task, Context], Any], task: Task, context: Context
    ) -> pb.WorkerMessage:
        try:
            value = function(task, context)
        except PermanentError as error:
            return self._result(
                task.id, pb.Result.OUTCOME_PERMANENT_ERROR, error=str(error) or "PermanentError"
            )
        except Cancelled:
            return self._result(task.id, pb.Result.OUTCOME_CANCELLED)
        except Exception as error:
            self._log.warning("handler failed", task_id=task.id, error_type=type(error).__name__)
            return self._result(
                task.id, pb.Result.OUTCOME_RETRYABLE_ERROR, error=str(error) or type(error).__name__
            )
        refs: tuple[str, ...] = ()
        if isinstance(value, Result):
            value, refs = value.json, value.refs
        try:
            encoded = b"" if value is None else json.dumps(value, allow_nan=False).encode()
        except TypeError, ValueError:
            return self._result(task.id, pb.Result.OUTCOME_PERMANENT_ERROR, error="the result is not JSON")
        return self._result(task.id, pb.Result.OUTCOME_SUCCESS, result_json=encoded, refs=refs)

    @staticmethod
    def _result(
        task_id: str,
        outcome: pb.Result.Outcome,
        error: str = "",
        result_json: bytes = b"",
        refs: tuple[str, ...] = (),
    ) -> pb.WorkerMessage:
        return pb.WorkerMessage(
            result=pb.Result(
                task_id=task_id,
                outcome=outcome,
                result_json=result_json,
                result_refs=list(refs),
                error=error_text(error),
            )
        )

    def _deliver(self, call: _Running, message: pb.WorkerMessage) -> None:
        with self._cond:
            send = self._send if call.generation == self._generation else None
        if send is None:
            return
        try:
            send(message)
        except Exception as error:
            self._log.warning(
                "result not sent", task_id=message.result.task_id, error_type=type(error).__name__
            )

    def _reply(self, task_id: str, outcome: pb.Result.Outcome, error: str) -> None:
        with self._cond:
            send = self._send
        if send is None:
            return
        try:
            send(self._result(task_id, outcome, error=error))
        except Exception as failure:
            self._log.warning("answer not sent", task_id=task_id, error_type=type(failure).__name__)
        self._log.info("assignment refused", task_id=task_id, outcome=_OUTCOMES[outcome])
