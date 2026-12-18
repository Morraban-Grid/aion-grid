"""The worker: one stream with the gateway at a time, with reconnection and a graceful stop (ADR-0133)."""

from __future__ import annotations

import queue
import threading
from collections.abc import Iterator

import grpc

from aion_worker import __version__
from aion_worker.backoff import Backoff
from aion_worker.config import Settings
from aion_worker.gen.aion.worker.v1 import worker_pb2 as pb
from aion_worker.gen.aion.worker.v1 import worker_pb2_grpc as pb_grpc
from aion_worker.log import StructuredLogger
from aion_worker.runner import Runner
from aion_worker.sdk import HandlerRegistry

DEFAULT_HEARTBEAT = 10.0
# What a stop waits for after it cancelled the handlers that did not finish.
CANCEL_WAIT = 2.0
_FATAL = (grpc.StatusCode.UNAUTHENTICATED, grpc.StatusCode.INVALID_ARGUMENT)

EXIT_STOPPED = 0
EXIT_REFUSED = 1
EXIT_CONFIG = 2


class _Refused(Exception):
    """The gateway refused the worker for a reason that trying again cannot fix."""


class Worker:
    def __init__(
        self,
        settings: Settings,
        registry: HandlerRegistry,
        log: StructuredLogger,
        backoff: Backoff | None = None,
    ) -> None:
        self._settings = settings
        self._registry = registry
        self._log = log
        self._backoff = backoff if backoff is not None else Backoff()
        self._runner = Runner(registry, settings.concurrency, log)
        self._stopping = threading.Event()
        self._force = threading.Event()
        self._grace = settings.grace
        self._lock = threading.Lock()

    def stop(self, grace: float | None = None) -> None:
        """Start the stop: the smaller grace wins. A second call does not wait for the handlers any more."""
        with self._lock:
            if self._stopping.is_set():
                self._force.set()
                return
            if grace is not None and grace > 0:
                self._grace = min(self._grace, grace)
            self._stopping.set()

    def run(self) -> int:
        if len(self._registry) == 0:
            self._log.error("no handler is registered: there is nothing to run")
            return EXIT_CONFIG
        try:
            while not self._stopping.is_set():
                self._serve_once()
                if self._stopping.is_set():
                    break
                wait = self._backoff.next()
                self._log.warning("stream lost: connecting again", retry_in=round(wait, 2))
                self._stopping.wait(wait)
        except _Refused:
            return EXIT_REFUSED
        finally:
            self._runner.close()
        self._log.info("stopped")
        return EXIT_STOPPED

    def _requests(self, out: queue.Queue[pb.WorkerMessage | None]) -> Iterator[pb.WorkerMessage]:
        while True:
            message = out.get()
            if message is None:
                return
            yield message

    def _serve_once(self) -> None:
        s = self._settings
        out: queue.Queue[pb.WorkerMessage | None] = queue.Queue()
        channel = grpc.insecure_channel(s.gateway_addr)
        call = pb_grpc.WorkerServiceStub(channel).Connect(
            self._requests(out), metadata=(("authorization", f"Bearer {s.token}"),)
        )
        registered = threading.Event()
        over = threading.Event()
        reader_done = threading.Event()
        stopper = threading.Thread(
            target=self._stopper, args=(call, out, registered, over, reader_done), daemon=True, name="stopper"
        )
        stopper.start()
        out.put(
            pb.WorkerMessage(
                register=pb.Register(
                    worker_id=s.worker_id,
                    task_types=self._registry.types(),
                    concurrency=s.concurrency,
                    version=__version__,
                )
            )
        )
        self._log.info("connecting", gateway=s.gateway_addr)
        try:
            self._read(call, out, registered, over)
        except grpc.RpcError as error:
            code = error.code() if isinstance(error, grpc.Call) else None
            if code in _FATAL and not self._stopping.is_set():
                self._log.error("the gateway refused the worker", code=code.name if code else "")
                raise _Refused from error
        finally:
            reader_done.set()
            over.set()
            self._runner.detach()
            out.put(None)
            call.cancel()
            channel.close()
            stopper.join(CANCEL_WAIT + 1)

    def _read(
        self,
        call: Iterator[pb.GatewayMessage],
        out: queue.Queue[pb.WorkerMessage | None],
        registered: threading.Event,
        over: threading.Event,
    ) -> None:
        first = next(call, None)
        if first is None or first.WhichOneof("msg") != "registered":
            self._log.warning("protocol error: the gateway did not answer Registered")
            return
        interval = float(first.registered.heartbeat_interval_seconds)
        if interval <= 0:
            self._log.warning("the heartbeat interval of the gateway is not valid: using 10 s")
            interval = DEFAULT_HEARTBEAT
        self._runner.attach(out.put)
        self._backoff.reset()
        registered.set()
        self._log.info("registered", heartbeat_interval=interval, task_types=self._registry.types())
        threading.Thread(
            target=self._beats, args=(out, over, interval), daemon=True, name="heartbeats"
        ).start()
        for message in call:
            kind = message.WhichOneof("msg")
            if kind == "assignment":
                self._runner.assign(message.assignment)
            elif kind == "cancel":
                self._runner.cancel(message.cancel.task_id)
            elif kind == "shutdown":
                self._log.info("shutdown received", grace_seconds=message.shutdown.grace_seconds)
                self.stop(float(message.shutdown.grace_seconds))

    def _beats(
        self, out: queue.Queue[pb.WorkerMessage | None], over: threading.Event, interval: float
    ) -> None:
        while not over.wait(interval):
            out.put(
                pb.WorkerMessage(
                    heartbeat=pb.Heartbeat(worker_id=self._settings.worker_id, running=self._runner.running())
                )
            )

    def _stopper(
        self,
        call: grpc.Call,
        out: queue.Queue[pb.WorkerMessage | None],
        registered: threading.Event,
        over: threading.Event,
        reader_done: threading.Event,
    ) -> None:
        """Waits for a stop and ends the session: drain, wait for the handlers, cancel the rest, close."""
        while not (self._stopping.is_set() or over.is_set()):
            self._stopping.wait(0.05)
        if over.is_set():
            return
        if registered.is_set():
            self._log.info("draining", grace=self._grace)
            out.put(pb.WorkerMessage(draining=pb.Draining(worker_id=self._settings.worker_id)))
            if not self._wait_idle(self._grace):
                self._log.warning(
                    "the grace time ended: the handlers left are cancelled", running=self._runner.running()
                )
                self._runner.cancel_all()
                self._wait_idle(CANCEL_WAIT)
            out.put(None)  # closes our side after the results: the gateway ends the stream
            reader_done.wait(CANCEL_WAIT)
        call.cancel()

    def _wait_idle(self, seconds: float) -> bool:
        waited = 0.0
        while waited < seconds and not self._force.is_set():
            if self._runner.wait_idle(min(0.05, seconds - waited)):
                return True
            waited += 0.05
        return self._runner.running() == 0
