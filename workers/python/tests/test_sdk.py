import threading
from datetime import UTC, datetime

import pytest

from aion_worker import Cancelled, Context, HandlerRegistry, PermanentError, Result, Task


def noop(task: Task, context: Context) -> None:
    return None


# AC-037-03
def test_ac_037_03_a_handler_is_registered_with_a_decorator() -> None:
    registry = HandlerRegistry()

    @registry.handler("csv.process")
    def process(task: Task, context: Context) -> Result:
        return Result({"rows": 1})

    registry.register("image.resize", noop)

    assert registry.types() == ["csv.process", "image.resize"]
    assert registry.get("csv.process") is process
    assert registry.get("other") is None
    assert len(registry) == 2


# AC-037-03
def test_ac_037_03_bad_registrations_fail_at_once() -> None:
    registry = HandlerRegistry()
    registry.register("a", noop)
    with pytest.raises(ValueError, match="already"):
        registry.register("a", noop)
    for empty in ("", "  "):
        with pytest.raises(ValueError, match="empty"):
            registry.register(empty, noop)
    with pytest.raises(TypeError, match="callable"):
        registry.register("b", "not a function")  # type: ignore[arg-type]


# AC-037-03
def test_ac_037_03_the_task_has_what_the_assignment_carries() -> None:
    deadline = datetime(2026, 12, 18, 12, 0, tzinfo=UTC)
    task = Task(
        id="t", type="a", payload={"x": 1}, attempt=2, deadline=deadline, trace_context={"traceparent": "x"}
    )
    assert (task.id, task.payload, task.attempt, task.deadline) == ("t", {"x": 1}, 2, deadline)
    with pytest.raises(AttributeError):
        task.id = "other"  # type: ignore[misc]


# AC-037-08
def test_ac_037_08_the_context_raises_once_cancelled() -> None:
    event = threading.Event()
    context = Context(event)
    context.raise_if_cancelled()
    assert not context.cancelled.is_set()
    event.set()
    with pytest.raises(Cancelled):
        context.raise_if_cancelled()


# AC-037-09
def test_ac_037_09_the_context_tells_the_time_that_is_left() -> None:
    now = [1000.0]
    deadline = datetime.fromtimestamp(1030.0, UTC)
    context = Context(threading.Event(), deadline, clock=lambda: now[0])
    assert context.deadline == deadline
    assert context.remaining() == pytest.approx(30.0)
    now[0] = 1029.5
    assert context.remaining() == pytest.approx(0.5)
    now[0] = 2000.0
    assert context.remaining() == 0.0
    context.raise_if_cancelled()  # a passed deadline is not a cancel: the gateway sends Cancel
    assert Context(threading.Event()).remaining() is None


def test_the_errors_are_exceptions() -> None:
    assert issubclass(PermanentError, Exception)
    assert issubclass(Cancelled, Exception)
    assert Result().json is None
    assert Result().refs == ()
