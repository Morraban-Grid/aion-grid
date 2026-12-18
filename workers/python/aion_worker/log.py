"""JSON logs, one line each. They carry ids and never the payload, the result, the token or an error text."""

from __future__ import annotations

import json
import sys
import threading
from datetime import UTC, datetime
from typing import Any, TextIO

_LEVELS = {"debug": 10, "info": 20, "warn": 30, "error": 40}


class StructuredLogger:
    def __init__(self, level: str, worker_id: str, stream: TextIO | None = None) -> None:
        self._level = _LEVELS[level]
        self._worker_id = worker_id
        self._stream = stream if stream is not None else sys.stdout
        self._lock = threading.Lock()

    def _write(self, level: str, msg: str, fields: dict[str, Any]) -> None:
        if _LEVELS[level] < self._level:
            return
        now = datetime.now(UTC).strftime("%Y-%m-%dT%H:%M:%S.%f")[:-3] + "Z"
        line = {
            "time": now,
            "level": level,
            "msg": msg,
            "service": "aion",
            "role": "python-worker",
            "worker_id": self._worker_id,
            **fields,
        }
        with self._lock:
            self._stream.write(json.dumps(line, default=str) + "\n")
            self._stream.flush()

    def debug(self, msg: str, **fields: Any) -> None:
        self._write("debug", msg, fields)

    def info(self, msg: str, **fields: Any) -> None:
        self._write("info", msg, fields)

    def warning(self, msg: str, **fields: Any) -> None:
        self._write("warn", msg, fields)

    def error(self, msg: str, **fields: Any) -> None:
        self._write("error", msg, fields)
