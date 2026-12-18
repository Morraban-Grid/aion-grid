"""What the author of a handler uses: the task, the context, the result, the errors and the registry."""

from __future__ import annotations

import threading
import time
from collections.abc import Callable, Mapping
from dataclasses import dataclass, field
from datetime import datetime
from typing import Any


class PermanentError(Exception):
    """Raised by a handler when trying again cannot fix the problem (FR-021)."""


class Cancelled(Exception):
    """Raised by a handler that stopped because the task was cancelled."""


@dataclass(frozen=True)
class Task:
    """The task that a handler runs. The payload is the JSON that the client sent, parsed."""

    id: str
    type: str
    payload: Any
    attempt: int
    deadline: datetime | None = None
    trace_context: Mapping[str, str] = field(default_factory=dict)


@dataclass(frozen=True)
class Result:
    """What a handler returns: JSON and references to stored objects, both optional."""

    json: Any = None
    refs: tuple[str, ...] = ()


class Context:
    """What the SDK tells a handler while it runs (ADR-0131)."""

    def __init__(
        self,
        cancelled: threading.Event,
        deadline: datetime | None = None,
        clock: Callable[[], float] = time.time,
        log: Callable[..., None] | None = None,
    ) -> None:
        self._log = log
        self.cancelled = cancelled
        self.deadline = deadline
        self._clock = clock

    def remaining(self) -> float | None:
        """Seconds until the deadline (never negative), or None when the task has no deadline."""
        if self.deadline is None:
            return None
        return max(0.0, self.deadline.timestamp() - self._clock())

    def info(self, msg: str, **fields: Any) -> None:
        """Write a log line with the task id. Never give it a value of the payload or of a file."""
        if self._log is not None:
            self._log(msg, **fields)

    def raise_if_cancelled(self) -> None:
        """Raise Cancelled when the task was cancelled, the worker stops or the stream was lost."""
        if self.cancelled.is_set():
            raise Cancelled


Handler = Callable[[Task, Context], Any]


class HandlerRegistry:
    """The handlers of a worker by task type."""

    def __init__(self) -> None:
        self._handlers: dict[str, Handler] = {}
        self._hooks: list[Callable[[Mapping[str, str]], None]] = []

    def on_start(self, hook: Callable[[Mapping[str, str]], None]) -> None:
        """Run the function with the environment before the worker starts; it raises ConfigError."""
        self._hooks.append(hook)

    def start(self, env: Mapping[str, str]) -> None:
        for hook in self._hooks:
            hook(env)

    def register(self, task_type: str, function: Handler) -> Handler:
        if not isinstance(task_type, str) or not task_type.strip():
            raise ValueError("the task type of a handler is empty")
        if not callable(function):
            raise TypeError(f"the handler of {task_type!r} is not callable")
        if task_type in self._handlers:
            raise ValueError(f"the type {task_type!r} already has a handler")
        self._handlers[task_type] = function
        return function

    def handler(self, task_type: str) -> Callable[[Handler], Handler]:
        """Decorator: register the function for a task type."""

        def decorate(function: Handler) -> Handler:
            return self.register(task_type, function)

        return decorate

    def get(self, task_type: str) -> Handler | None:
        return self._handlers.get(task_type)

    def types(self) -> list[str]:
        return sorted(self._handlers)

    def __len__(self) -> int:
        return len(self._handlers)


default_registry = HandlerRegistry()
handler = default_registry.handler
