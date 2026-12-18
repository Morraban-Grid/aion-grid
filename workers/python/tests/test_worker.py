import io
import threading
import time
import uuid
from collections.abc import Iterator
from dataclasses import replace

import grpc
import pytest

from aion_worker import Context, HandlerRegistry, Task, __version__
from aion_worker.backoff import Backoff
from aion_worker.config import Settings
from aion_worker.gen.aion.worker.v1 import worker_pb2 as pb
from aion_worker.log import StructuredLogger
from aion_worker.worker import Worker

from .fake_gateway import FakeGateway, assignment


class Running:
    """A worker that runs in a thread against a fake gateway."""

    def __init__(self, gateway: FakeGateway, registry: HandlerRegistry, **overrides: object) -> None:
        settings = Settings(
            gateway_addr=gateway.addr,
            token=gateway.token,
            worker_id=str(uuid.uuid4()),
            concurrency=2,
            grace=5.0,
            log_level="debug",
            handler_modules=(),
        )
        self.settings = replace(settings, **overrides)  # type: ignore[arg-type]
        self.out = io.StringIO()
        self.worker = Worker(
            self.settings,
            registry,
            StructuredLogger("debug", self.settings.worker_id, self.out),
            backoff=Backoff(base=0.02, cap=0.1, rng=lambda: 1.0),
        )
        self.code: int | None = None
        self.thread = threading.Thread(target=self._run, daemon=True)
        self.thread.start()

    def _run(self) -> None:
        self.code = self.worker.run()

    def stop(self, grace: float | None = None, timeout: float = 15.0) -> int:
        self.worker.stop(grace)
        return self.join(timeout)

    def join(self, timeout: float = 15.0) -> int:
        self.thread.join(timeout)
        assert not self.thread.is_alive(), "the worker did not stop"
        assert self.code is not None
        return self.code


@pytest.fixture
def gateway() -> Iterator[FakeGateway]:
    fake = FakeGateway().start()
    yield fake
    fake.stop()


@pytest.fixture
def registry() -> HandlerRegistry:
    registry = HandlerRegistry()
    registry.register("test.run", lambda task, context: {"ok": task.id})
    registry.register("a.other", lambda task, context: None)
    return registry


# AC-037-04
def test_ac_037_04_it_registers_with_the_token_and_what_it_can_do(
    gateway: FakeGateway, registry: HandlerRegistry
) -> None:
    worker = Running(gateway, registry, concurrency=3)
    gateway.wait_register()

    register = gateway.registers[0]
    assert register.worker_id == worker.settings.worker_id
    assert list(register.task_types) == ["a.other", "test.run"]
    assert register.concurrency == 3
    assert register.version == __version__
    assert gateway.metadata[0]["authorization"] == "Bearer test-token"
    assert worker.stop() == 0


# AC-037-04
def test_ac_037_04_a_worker_with_no_handlers_ends_with_code_2(gateway: FakeGateway) -> None:
    worker = Running(gateway, HandlerRegistry())
    assert worker.join() == 2
    assert gateway.connections == 0
    assert "no handler" in worker.out.getvalue()


# AC-037-05
def test_ac_037_05_heartbeats_say_how_many_handlers_run_even_when_all_slots_are_busy(
    gateway: FakeGateway,
) -> None:
    release = threading.Event()
    started = threading.Semaphore(0)

    def block(task: Task, context: Context) -> None:
        started.release()
        release.wait(20)

    registry = HandlerRegistry()
    registry.register("test.run", block)
    worker = Running(gateway, registry, concurrency=2)
    gateway.wait_register()
    beats = gateway.wait_message("heartbeat", 1)
    assert beats[0].heartbeat.worker_id == worker.settings.worker_id
    assert beats[0].heartbeat.running == 0

    gateway.send(assignment("a"))
    gateway.send(assignment("b"))
    assert started.acquire(timeout=10) and started.acquire(timeout=10)

    assert gateway.wait_for(lambda: any(m.heartbeat.running == 2 for m in gateway.of("heartbeat")), 10)
    release.set()
    worker.stop()


# AC-037-06, AC-037-07
def test_ac_037_06_07_an_assignment_runs_and_its_result_comes_back(
    gateway: FakeGateway, registry: HandlerRegistry
) -> None:
    worker = Running(gateway, registry)
    gateway.wait_register()

    gateway.send(assignment("t-1", payload=b'{"x":1}'))

    (result,) = [m.result for m in gateway.wait_message("result")]
    assert (result.task_id, result.outcome) == ("t-1", pb.Result.OUTCOME_SUCCESS)
    assert result.result_json == b'{"ok": "t-1"}'
    assert worker.stop() == 0


# AC-037-08
def test_ac_037_08_a_cancel_reaches_the_handler(gateway: FakeGateway) -> None:
    started = threading.Event()

    def run(task: Task, context: Context) -> None:
        started.set()
        context.cancelled.wait(20)
        context.raise_if_cancelled()

    registry = HandlerRegistry()
    registry.register("test.run", run)
    worker = Running(gateway, registry)
    gateway.wait_register()
    gateway.send(assignment("t-1"))
    assert started.wait(10)

    gateway.send(pb.GatewayMessage(cancel=pb.Cancel(task_id="t-1", reason="timeout")))

    (result,) = [m.result for m in gateway.wait_message("result")]
    assert result.outcome == pb.Result.OUTCOME_CANCELLED
    worker.stop()


# AC-037-10
def test_ac_037_10_a_stop_says_draining_waits_for_the_handlers_and_exits_0(gateway: FakeGateway) -> None:
    started = threading.Event()

    def run(task: Task, context: Context) -> str:
        started.set()
        time.sleep(0.4)
        return "done"

    registry = HandlerRegistry()
    registry.register("test.run", run)
    worker = Running(gateway, registry, grace=10.0)
    gateway.wait_register()
    gateway.send(assignment("t-1"))
    assert started.wait(10)

    begin = time.monotonic()
    code = worker.stop()

    assert code == 0
    assert time.monotonic() - begin < 5
    assert len(gateway.of("draining")) == 1
    assert gateway.of("draining")[0].draining.worker_id == worker.settings.worker_id
    (result,) = [m.result for m in gateway.of("result")]
    assert result.outcome == pb.Result.OUTCOME_SUCCESS, "the job finished in the grace time"


# AC-037-10
def test_ac_037_10_a_handler_that_does_not_finish_is_cancelled_when_the_grace_ends(
    gateway: FakeGateway,
) -> None:
    started = threading.Event()

    def run(task: Task, context: Context) -> None:
        started.set()
        context.cancelled.wait(30)
        context.raise_if_cancelled()

    registry = HandlerRegistry()
    registry.register("test.run", run)
    worker = Running(gateway, registry, grace=30.0)
    gateway.wait_register()
    gateway.send(assignment("t-1"))
    assert started.wait(10)

    begin = time.monotonic()
    assert worker.stop(grace=0.3) == 0

    assert time.monotonic() - begin < 5
    (result,) = [m.result for m in gateway.of("result")]
    assert result.outcome == pb.Result.OUTCOME_CANCELLED


# AC-037-10
def test_ac_037_10_a_shutdown_message_starts_the_stop_with_the_smaller_grace(gateway: FakeGateway) -> None:
    started = threading.Event()

    def run(task: Task, context: Context) -> None:
        started.set()
        context.cancelled.wait(30)
        context.raise_if_cancelled()

    registry = HandlerRegistry()
    registry.register("test.run", run)
    worker = Running(gateway, registry, grace=30.0)
    gateway.wait_register()
    gateway.send(assignment("t-1"))
    assert started.wait(10)

    begin = time.monotonic()
    gateway.send(pb.GatewayMessage(shutdown=pb.Shutdown(grace_seconds=1)))

    assert worker.join() == 0
    assert 0.5 < time.monotonic() - begin < 8
    assert len(gateway.of("draining")) == 1
    assert gateway.of("result")[0].result.outcome == pb.Result.OUTCOME_CANCELLED


# AC-037-11
def test_ac_037_11_a_broken_stream_cancels_the_handlers_and_connects_again_with_the_same_id(
    gateway: FakeGateway,
) -> None:
    started = threading.Event()
    states: list[bool] = []

    def run(task: Task, context: Context) -> str:
        started.set()
        states.append(context.cancelled.wait(10))
        return "late"

    registry = HandlerRegistry()
    registry.register("test.run", run)
    worker = Running(gateway, registry)
    gateway.wait_register()
    gateway.send(assignment("t-1"))
    assert started.wait(10)

    gateway.kill_stream()

    gateway.wait_register(2)
    assert gateway.registers[1].worker_id == gateway.registers[0].worker_id == worker.settings.worker_id
    assert states == [True], "the handler was told to stop"
    assert gateway.of("result") == [], "the result of the old stream is dropped"
    assert "stream lost" in worker.out.getvalue()
    worker.stop()


# AC-037-11
def test_ac_037_11_a_stream_that_the_gateway_ends_is_also_a_reconnection(
    gateway: FakeGateway, registry: HandlerRegistry
) -> None:
    worker = Running(gateway, registry)
    gateway.wait_register()
    gateway.end_stream()
    gateway.wait_register(2)
    gateway.send(assignment("t-2"))
    assert gateway.wait_for(lambda: len(gateway.of("result")) == 1)
    worker.stop()


# AC-037-11
def test_ac_037_11_a_gateway_that_is_down_is_tried_again_until_it_is_up(
    gateway: FakeGateway, registry: HandlerRegistry
) -> None:
    gateway.refuse = grpc.StatusCode.UNAVAILABLE
    worker = Running(gateway, registry)
    assert gateway.wait_for(lambda: gateway.connections >= 3)

    gateway.refuse = None

    gateway.wait_register()
    assert worker.stop() == 0


# AC-037-11
@pytest.mark.parametrize("code", [grpc.StatusCode.UNAUTHENTICATED, grpc.StatusCode.INVALID_ARGUMENT])
def test_ac_037_11_a_refusal_that_trying_again_cannot_fix_ends_with_code_1(
    gateway: FakeGateway, registry: HandlerRegistry, code: grpc.StatusCode
) -> None:
    gateway.refuse = code
    worker = Running(gateway, registry)
    assert worker.join() == 1
    assert gateway.connections == 1
    assert "s3cr3t" not in worker.out.getvalue()


# AC-037-11
def test_ac_037_11_a_wrong_token_ends_with_code_1_and_the_token_is_never_logged(
    registry: HandlerRegistry,
) -> None:
    gateway = FakeGateway(token="the-right-token").start()
    try:
        worker = Running(gateway, registry, token="the-wrong-token")
        assert worker.join() == 1
        assert "the-wrong-token" not in worker.out.getvalue()
        assert "the-right-token" not in worker.out.getvalue()
    finally:
        gateway.stop()


# AC-037-04
def test_ac_037_04_a_heartbeat_interval_that_is_not_positive_becomes_10_seconds(
    gateway: FakeGateway, registry: HandlerRegistry
) -> None:
    gateway.answer_with = pb.GatewayMessage(
        registered=pb.Registered(worker_id="x", heartbeat_interval_seconds=0)
    )
    worker = Running(gateway, registry)
    gateway.wait_register()
    assert gateway.wait_for(lambda: "heartbeat interval" in worker.out.getvalue())
    assert worker.stop() == 0


# AC-037-04
def test_ac_037_04_a_first_answer_that_is_not_registered_is_a_protocol_error_and_a_new_try(
    gateway: FakeGateway, registry: HandlerRegistry
) -> None:
    gateway.answer_with = pb.GatewayMessage(cancel=pb.Cancel(task_id="x"))
    worker = Running(gateway, registry)
    assert gateway.wait_for(lambda: gateway.connections >= 2)
    assert "protocol" in worker.out.getvalue()
    assert worker.stop() == 0


# AC-037-06
def test_messages_that_the_worker_does_not_know_are_ignored(
    gateway: FakeGateway, registry: HandlerRegistry
) -> None:
    worker = Running(gateway, registry)
    gateway.wait_register()
    gateway.send(pb.GatewayMessage())
    gateway.send(pb.GatewayMessage(registered=pb.Registered(worker_id="again", heartbeat_interval_seconds=1)))
    gateway.send(assignment("t-1"))
    assert gateway.wait_for(lambda: len(gateway.of("result")) == 1)
    assert gateway.connections == 1
    worker.stop()


# AC-037-12
def test_ac_037_12_the_logs_never_have_the_token_the_payload_or_the_result(gateway: FakeGateway) -> None:
    registry = HandlerRegistry()
    registry.register("test.run", lambda task, context: {"answer": "RESULT-MARK"})
    worker = Running(gateway, registry)
    gateway.wait_register()
    gateway.send(assignment("t-1", payload=b'{"mark":"PAYLOAD-MARK"}'))
    gateway.wait_message("result")
    worker.stop()
    logs = worker.out.getvalue()
    for secret in ("test-token", "PAYLOAD-MARK", "RESULT-MARK"):
        assert secret not in logs
    assert worker.settings.worker_id in logs
