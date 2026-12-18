"""The waits between connections (ADR-0133): 1 s, 2 s, 4 s ... up to 30 s, with full jitter."""

from __future__ import annotations

import random
from collections.abc import Callable


class Backoff:
    def __init__(
        self, base: float = 1.0, cap: float = 30.0, rng: Callable[[], float] = random.random
    ) -> None:
        self._base = base
        self._cap = cap
        self._rng = rng
        self._tries = 0

    def next(self) -> float:
        """The next wait: a random number between 0 and min(cap, base * 2^tries)."""
        limit = min(self._cap, self._base * (2**self._tries))
        self._tries += 1
        return self._rng() * limit

    def reset(self) -> None:
        self._tries = 0
