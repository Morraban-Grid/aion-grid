"""The settings of the worker, read from the environment. Errors name the variable, never its value."""

from __future__ import annotations

import re
import uuid
from collections.abc import Callable, Mapping
from dataclasses import dataclass
from typing import Any

_UNITS = {"ms": 0.001, "s": 1.0, "m": 60.0, "h": 3600.0}
_LEVELS = ("debug", "info", "warn", "error")


class ConfigError(Exception):
    """One or more settings are wrong. The message lists the variables."""


def _duration(value: str) -> float:
    match = re.fullmatch(r"(\d+)(ms|s|m|h)", value)
    if match is None:
        raise ValueError("expected a duration such as 30s, 2m or 500ms")
    seconds = int(match.group(1)) * _UNITS[match.group(2)]
    if seconds <= 0:
        raise ValueError("has to be more than zero")
    return seconds


def _count(value: str) -> int:
    if not value.isdigit() or int(value) < 1:
        raise ValueError("expected a number of 1 or more")
    return int(value)


def _uuid(value: str) -> str:
    return str(uuid.UUID(value))


def _level(value: str) -> str:
    if value not in _LEVELS:
        raise ValueError("expected debug, info, warn or error")
    return value


def _address(value: str) -> str:
    host, _, port = value.rpartition(":")
    if (not host and not port.isdigit()) or not port.isdigit():
        raise ValueError("expected host:port")
    return value


def _modules(value: str) -> tuple[str, ...]:
    names = tuple(name.strip() for name in value.split(",") if name.strip())
    if not names:
        raise ValueError("expected at least one module")
    return names


def _required(value: str) -> str:
    if not value:
        raise ValueError("is required")
    return value


@dataclass(frozen=True)
class Settings:
    gateway_addr: str
    token: str
    worker_id: str
    concurrency: int
    grace: float
    log_level: str
    handler_modules: tuple[str, ...]

    @classmethod
    def load(cls, env: Mapping[str, str]) -> Settings:
        errors: list[str] = []

        def read(name: str, default: str, parse: Callable[[str], Any]) -> Any:
            raw = env.get(name, "")
            try:
                return parse(raw if raw != "" else default)
            except ValueError:
                errors.append(f"{name}: {'is required' if raw == '' and default == '' else 'is not valid'}")
                return None

        settings = cls(
            gateway_addr=read("AION_GATEWAY_ADDR", "127.0.0.1:50061", _address),
            token=read("AION_GATEWAY_TOKEN", "", _required),
            worker_id=read("AION_WORKER_ID", str(uuid.uuid4()), _uuid),
            concurrency=read("AION_WORKER_CONCURRENCY", "4", _count),
            grace=read("AION_SHUTDOWN_GRACE", "30s", _duration),
            log_level=read("AION_LOG_LEVEL", "info", _level),
            handler_modules=read("AION_HANDLER_MODULES", "aion_worker.handlers", _modules),
        )
        if errors:
            raise ConfigError("invalid configuration: " + "; ".join(errors))
        return settings
