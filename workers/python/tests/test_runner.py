import io
import json
import threading
import time
from collections.abc import Callable
from datetime import UTC, datetime, timedelta
from typing import Any

import pytest

from aion_worker import Cancelled, Context, HandlerRegistry, PermanentError, Result, Task
from aion_worker.gen.aion.worker.v1 import worker_pb2 as pb
from aion_worker.log import StructuredLogger
from aion_worker.runner import Runner


class Rig:
    def __init__(self, concurrency: int = 2) -> None:
        self.registry = HandlerRegistry()
        self.out = io.StringIO()
        self.sent: list[pb.WorkerMessage] = []
        self.cond = threading.Condition()
        self.runner = Runner(self.registry, concurrency, StructuredLogger("debug", "w-1", self.out))
        self.runner.attach(self.send)

    def send(self, message: pb.WorkerMessage) -> None:
        with self.cond:
            self.sent.append(message)
            self.cond.notify_all()

    def results(self, count: int = 1) -> list[pb.Result]:
        with self.cond:
            assert self.cond.wait_for(lambda: len(self.sent) >= count, 10), "no result"
            return [m.result for m in self.sent]

    def assign(
        self, task_id: str = "t-1", task_type: str = "test.run", payload: bytes = b'{"a":1}', **extra: Any
    ) -> None:
        self.runner.assign(
            pb.Assignment(task_id=task_id, type=task_type, payload_json=payload, attempt=1, **extra)
        )


@pytest.fixture
def rig() -> Rig:
    return Rig()


# AC-037-06, AC-037-07
def test_ac_037_06_07_the_handler_runs_with_the_task_and_its_return_value_is_the_result(rig: Rig) -> None:
    seen: list[Task] = []

    def run(task: Task, context: Context) -> Result:
        seen.append(task)
        return Result({"rows": 3}, refs=("s3://aion-files/x",))

    rig.registry.register("test.run", run)
    deadline = int((datetime.now(UTC) + timedelta(minutes=1)).timestamp() * 1000)
    rig.assign(deadline_unix_ms=deadline, trace_context={"traceparent": "00-aa-bb-01"})

    (result,) = rig.results()
    assert result.task_id == "t-1"
    assert result.outcome == pb.Result.OUTCOME_SUCCESS
    assert json.loads(result.result_json) == {"rows": 3}
    assert list(result.result_refs) == ["s3://aion-files/x"]
    task = seen[0]
    assert (task.id, task.type, task.payload, task.attempt) == ("t-1", "test.run", {"a": 1}, 1)
    assert task.trace_context == {"traceparent": "00-aa-bb-01"}
    assert task.deadline is not None and abs((task.deadline.timestamp() * 1000) - deadline) < 1


# AC-037-07
@pytest.mark.parametrize(
    ("value", "expected"),
    [({"a": 1}, {"a": 1}), ([1, 2], [1, 2]), ("text", "text"), (7, 7), (True, True)],
)
def test_ac_037_07_a_plain_json_value_is_a_result(rig: Rig, value: Any, expected: Any) -> None:
    rig.registry.register("test.run", lambda task, context: value)
    rig.assign()
    (result,) = rig.results()
    assert result.outcome == pb.Result.OUTCOME_SUCCESS
    assert json.loads(result.result_json) == expected


# AC-037-07
def test_ac_037_07_nothing_returned_is_a_success_without_json(rig: Rig) -> None:
    rig.registry.register("test.run", lambda task, context: None)
    rig.assign()
    (result,) = rig.results()
    assert result.outcome == pb.Result.OUTCOME_SUCCESS
    assert result.result_json == b""


# AC-037-07
def test_ac_037_07_each_error_has_its_outcome(rig: Rig) -> None:
    def permanent(task: Task, context: Context) -> None:
        raise PermanentError("the file is not a csv")

    def cancelled(task: Task, context: Context) -> None:
        raise Cancelled

    def retryable(task: Task, context: Context) -> None:
        raise RuntimeError("the disk is full")

    def silent(task: Task, context: Context) -> None:
        raise ConnectionError

    for name, function in [("p", permanent), ("c", cancelled), ("r", retryable), ("s", silent)]:
        rig.registry.register(name, function)
        rig.assign(task_id=name, task_type=name)
    by_id = {r.task_id: r for r in rig.results(4)}
    assert by_id["p"].outcome == pb.Result.OUTCOME_PERMANENT_ERROR
    assert by_id["p"].error == "the file is not a csv"
    assert by_id["c"].outcome == pb.Result.OUTCOME_CANCELLED
    assert by_id["r"].outcome == pb.Result.OUTCOME_RETRYABLE_ERROR
    assert by_id["r"].error == "the disk is full"
    assert by_id["s"].outcome == pb.Result.OUTCOME_RETRYABLE_ERROR
    assert by_id["s"].error == "ConnectionError", "an exception without text says its type"


# AC-037-07
def test_ac_037_07_the_error_text_is_valid_utf8_and_at_most_4_kib(rig: Rig) -> None:
    text = "é" * 3000 + "\x00end"

    def run(task: Task, context: Context) -> None:
        raise RuntimeError(text)

    rig.registry.register("test.run", run)
    rig.assign()
    (result,) = rig.results()
    assert len(result.error.encode()) <= 4096
    assert "\x00" not in result.error
    result.error.encode("utf-8").decode("utf-8")
    assert result.error.startswith("é")


# AC-037-07
def test_ac_037_07_a_result_that_is_not_json_is_permanent(rig: Rig) -> None:
    rig.registry.register("test.run", lambda task, context: {"x": object()})
    rig.registry.register("nan", lambda task, context: {"x": float("nan")})
    rig.assign()
    rig.assign(task_id="t-2", task_type="nan")
    assert {r.outcome for r in rig.results(2)} == {pb.Result.OUTCOME_PERMANENT_ERROR}


# AC-037-07
def test_ac_037_07_a_payload_that_is_not_json_is_permanent_and_the_handler_does_not_run(rig: Rig) -> None:
    called: list[bool] = []
    rig.registry.register("test.run", lambda task, context: called.append(True))
    rig.assign(payload=b"{not json")
    (result,) = rig.results()
    assert result.outcome == pb.Result.OUTCOME_PERMANENT_ERROR
    assert not called


# AC-037-06
def test_ac_037_06_a_type_without_handler_is_permanent(rig: Rig) -> None:
    rig.assign(task_type="unknown")
    (result,) = rig.results()
    assert result.outcome == pb.Result.OUTCOME_PERMANENT_ERROR
    assert "unknown" in result.error


# AC-037-06
def test_ac_037_06_never_more_handlers_than_the_concurrency_and_a_busy_worker_says_retryable() -> None:
    rig = Rig(concurrency=2)
    release = threading.Event()
    started = threading.Semaphore(0)

    def wait(task: Task, context: Context) -> None:
        started.release()
        release.wait(10)

    rig.registry.register("test.run", wait)
    rig.assign(task_id="a")
    rig.assign(task_id="b")
    assert started.acquire(timeout=10) and started.acquire(timeout=10)
    assert rig.runner.running() == 2

    rig.assign(task_id="c")
    (busy,) = rig.results()
    assert busy.task_id == "c"
    assert busy.outcome == pb.Result.OUTCOME_RETRYABLE_ERROR
    assert rig.runner.running() == 2

    release.set()
    assert rig.runner.wait_idle(10)
    assert {r.task_id for r in rig.results(3)} == {"a", "b", "c"}
    assert rig.runner.running() == 0


# AC-037-06
def test_ac_037_06_the_same_task_twice_runs_once(rig: Rig) -> None:
    release = threading.Event()
    calls: list[str] = []

    def run(task: Task, context: Context) -> None:
        calls.append(task.id)
        release.wait(10)

    rig.registry.register("test.run", run)
    rig.assign()
    rig.assign()
    release.set()
    assert rig.runner.wait_idle(10)
    assert calls == ["t-1"]
    assert len(rig.results()) == 1


# AC-037-08
def test_ac_037_08_cancel_sets_the_event_of_that_task_only(rig: Rig) -> None:
    started = threading.Semaphore(0)
    states: dict[str, bool] = {}

    def run(task: Task, context: Context) -> None:
        started.release()
        states[task.id] = context.cancelled.wait(1.0)
        context.raise_if_cancelled()

    rig.registry.register("test.run", run)
    rig.assign(task_id="a")
    rig.assign(task_id="b")
    assert started.acquire(timeout=10) and started.acquire(timeout=10)

    rig.runner.cancel("a")
    rig.runner.cancel("nobody")  # ignored

    by_id = {r.task_id: r for r in rig.results(2)}
    assert states == {"a": True, "b": False}
    assert by_id["a"].outcome == pb.Result.OUTCOME_CANCELLED
    assert by_id["b"].outcome == pb.Result.OUTCOME_SUCCESS


# AC-037-08
def test_ac_037_08_a_handler_that_ignores_the_event_is_not_killed(rig: Rig) -> None:
    done = threading.Event()

    def stubborn(task: Task, context: Context) -> str:
        time.sleep(0.2)
        done.set()
        return "finished anyway"

    rig.registry.register("test.run", stubborn)
    rig.assign()
    rig.runner.cancel("t-1")
    (result,) = rig.results()
    assert done.is_set()
    assert result.outcome == pb.Result.OUTCOME_SUCCESS


# AC-037-09
def test_ac_037_09_the_deadline_is_shown_and_does_not_stop_the_handler(rig: Rig) -> None:
    seen: list[tuple[datetime | None, float | None, bool]] = []

    def run(task: Task, context: Context) -> None:
        time.sleep(0.15)
        seen.append((context.deadline, context.remaining(), context.cancelled.is_set()))

    rig.registry.register("test.run", run)
    deadline = int((datetime.now(UTC) + timedelta(milliseconds=50)).timestamp() * 1000)
    rig.assign(deadline_unix_ms=deadline)
    (result,) = rig.results()
    assert result.outcome == pb.Result.OUTCOME_SUCCESS
    assert seen[0][0] is not None
    assert seen[0][1] == 0.0
    assert seen[0][2] is False, "the SDK does not cancel by itself"
    rig.assign(task_id="t-2")
    rig.results(2)
    assert seen[1][0] is None and seen[1][1] is None


# AC-037-10
def test_ac_037_10_cancel_all_sets_every_event_and_wait_idle_tells_when_they_ended(rig: Rig) -> None:
    started = threading.Semaphore(0)

    def run(task: Task, context: Context) -> None:
        started.release()
        context.cancelled.wait(10)
        context.raise_if_cancelled()

    rig.registry.register("test.run", run)
    rig.assign(task_id="a")
    rig.assign(task_id="b")
    assert started.acquire(timeout=10) and started.acquire(timeout=10)
    assert not rig.runner.wait_idle(0.05)

    rig.runner.cancel_all()

    assert rig.runner.wait_idle(10)
    assert {r.outcome for r in rig.results(2)} == {pb.Result.OUTCOME_CANCELLED}


# AC-037-11
def test_ac_037_11_a_detached_runner_cancels_and_drops_the_results(rig: Rig) -> None:
    started = threading.Event()

    def run(task: Task, context: Context) -> str:
        started.set()
        context.cancelled.wait(10)
        return "late"

    rig.registry.register("test.run", run)
    rig.assign()
    assert started.wait(10)

    rig.runner.detach()

    assert rig.runner.wait_idle(10)
    assert rig.sent == []


# AC-037-12
def test_ac_037_12_the_logs_have_ids_and_never_the_data() -> None:
    rig = Rig()

    def run(task: Task, context: Context) -> Result:
        if task.id == "bad":
            raise RuntimeError("the secret error text")
        return Result({"answer": "the secret result"})

    rig.registry.register("test.run", run)
    rig.assign(task_id="ok", payload=b'{"secret":"the secret payload"}')
    rig.assign(task_id="bad", payload=b"{}")
    rig.results(2)
    assert rig.runner.wait_idle(10)
    logs = rig.out.getvalue()
    for secret in ("the secret payload", "the secret result", "the secret error text"):
        assert secret not in logs
    lines = [json.loads(line) for line in logs.splitlines()]
    finished = [line for line in lines if line["msg"] == "assignment finished"]
    assert {line["task_id"] for line in finished} == {"ok", "bad"}
    assert {line["outcome"] for line in finished} == {"success", "retryable_error"}
    assert all(line["worker_id"] == "w-1" for line in lines)


def test_a_send_that_fails_does_not_kill_the_handler_thread() -> None:
    rig = Rig()

    def broken(message: pb.WorkerMessage) -> None:
        raise RuntimeError("the stream is closed")

    rig.runner.attach(broken)
    rig.registry.register("test.run", lambda task, context: None)
    rig.assign()
    assert rig.runner.wait_idle(10)
    assert rig.runner.running() == 0


def test_close_stops_the_pool(rig: Rig) -> None:
    rig.runner.close()
    callback: Callable[[], None] = rig.runner.close
    callback()
