"""A gateway in a thread that speaks the contract of spec 035 through the generated code."""

from __future__ import annotations

import queue
import threading
import time
from collections.abc import Callable, Iterator
from concurrent import futures
from typing import Any

import grpc

from aion_worker.gen.aion.worker.v1 import worker_pb2 as pb
from aion_worker.gen.aion.worker.v1 import worker_pb2_grpc as pb_grpc

_KILL = object()


class FakeGateway(pb_grpc.WorkerServiceServicer):  # type: ignore[misc]
    def __init__(self, token: str = "test-token", interval: int = 1) -> None:  # noqa: S107
        self.token = token
        self.interval = interval
        self.refuse: grpc.StatusCode | None = None
        self.answer_with: pb.GatewayMessage | None = None  # sent instead of Registered
        self.connections = 0
        self.registers: list[pb.Register] = []
        self.metadata: list[dict[str, str]] = []
        self.messages: list[pb.WorkerMessage] = []
        self._cond = threading.Condition()
        self._out: queue.Queue[Any] = queue.Queue()  # of the connection that is open
        self._server = grpc.server(futures.ThreadPoolExecutor(max_workers=8))
        pb_grpc.add_WorkerServiceServicer_to_server(self, self._server)
        self.port = self._server.add_insecure_port("127.0.0.1:0")

    def start(self) -> FakeGateway:
        self._server.start()
        return self

    def stop(self) -> None:
        self._server.stop(0).wait(5)

    @property
    def addr(self) -> str:
        return f"127.0.0.1:{self.port}"

    def Connect(
        self, request_iterator: Iterator[pb.WorkerMessage], context: grpc.ServicerContext
    ) -> Iterator[pb.GatewayMessage]:
        with self._cond:
            self.connections += 1
            self.metadata.append({key: str(value) for key, value in context.invocation_metadata()})
            self._cond.notify_all()
        if self.refuse is not None:
            context.abort(self.refuse, "refused")
        if self.metadata[-1].get("authorization") != f"Bearer {self.token}":
            context.abort(grpc.StatusCode.UNAUTHENTICATED, "the token is missing or wrong")
        mine: queue.Queue[Any] = queue.Queue()
        self._out = mine
        first = next(request_iterator)
        if first.WhichOneof("msg") != "register":
            context.abort(grpc.StatusCode.INVALID_ARGUMENT, "the first message has to be register")
        with self._cond:
            self.registers.append(first.register)
            self._cond.notify_all()
        if self.answer_with is not None:
            yield self.answer_with
        else:
            yield pb.GatewayMessage(
                registered=pb.Registered(
                    worker_id=first.register.worker_id, heartbeat_interval_seconds=self.interval
                )
            )
        context.add_callback(lambda: mine.put(None))
        threading.Thread(target=self._read, args=(request_iterator, mine), daemon=True).start()
        while True:
            item = mine.get()
            if item is None:
                return
            if item is _KILL:
                context.abort(grpc.StatusCode.UNAVAILABLE, "the gateway went away")
            yield item

    def _read(self, request_iterator: Iterator[pb.WorkerMessage], mine: queue.Queue[Any]) -> None:
        try:
            for message in request_iterator:
                with self._cond:
                    self.messages.append(message)
                    self._cond.notify_all()
        except grpc.RpcError:
            pass
        mine.put(None)  # the client closed its side: the stream ends, as the real gateway does

    # What a test does.
    def send(self, message: pb.GatewayMessage) -> None:
        self._out.put(message)

    def end_stream(self) -> None:
        self._out.put(None)

    def kill_stream(self) -> None:
        self._out.put(_KILL)

    def wait_for(self, condition: Callable[[], bool], timeout: float = 10.0) -> bool:
        deadline = time.monotonic() + timeout
        with self._cond:
            while not condition():
                left = deadline - time.monotonic()
                if left <= 0:
                    return False
                self._cond.wait(min(left, 0.1))
        return True

    def of(self, kind: str) -> list[pb.WorkerMessage]:
        with self._cond:
            return [m for m in self.messages if m.WhichOneof("msg") == kind]

    def wait_message(self, kind: str, count: int = 1, timeout: float = 10.0) -> list[pb.WorkerMessage]:
        assert self.wait_for(lambda: len(self.of(kind)) >= count, timeout), f"no {kind} message"
        return self.of(kind)

    def wait_register(self, count: int = 1, timeout: float = 10.0) -> None:
        assert self.wait_for(lambda: len(self.registers) >= count, timeout), "no register"


def assignment(
    task_id: str, task_type: str = "test.run", payload: bytes = b"{}", attempt: int = 1, deadline_ms: int = 0
) -> pb.GatewayMessage:
    return pb.GatewayMessage(
        assignment=pb.Assignment(
            task_id=task_id,
            type=task_type,
            payload_json=payload,
            attempt=attempt,
            deadline_unix_ms=deadline_ms,
            trace_context={"traceparent": "00-aa-bb-01"},
        )
    )
