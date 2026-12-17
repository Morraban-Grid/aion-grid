"""Verification of spec 035 on the Python side: the generated code of the worker contract."""

import os
import sys
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
# The only path that the code needs (AC-035-07).
sys.path.insert(0, str(ROOT / "workers" / "python"))

from aion_worker.gen.aion.worker.v1 import worker_pb2 as pb  # noqa: E402
from aion_worker.gen.aion.worker.v1 import worker_pb2_grpc  # noqa: E402

TESTDATA = ROOT / "proto" / "testdata"
TASK_ID = "01a277c2-e346-7096-b716-76546ef25c5e"


def assignment():
    return pb.Assignment(
        task_id=TASK_ID,
        type="chaos.run",
        payload_json=b'{"sleep_ms":1}',
        attempt=2,
        deadline_unix_ms=1797000000000,
        trace_context={"traceparent": "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"},
    )


def result():
    return pb.Result(
        task_id=TASK_ID,
        outcome=pb.Result.OUTCOME_RETRYABLE_ERROR,
        result_json=b'{"rows":3}',
        result_refs=["s3://aion-files/t/out.csv"],
        error="the file is not ready",
    )


class ContractTest(unittest.TestCase):
    def test_ac_035_07_the_stubs_import_and_have_the_service(self):
        self.assertTrue(hasattr(worker_pb2_grpc, "WorkerServiceStub"))
        self.assertTrue(hasattr(worker_pb2_grpc, "WorkerServiceServicer"))
        self.assertTrue(hasattr(worker_pb2_grpc, "add_WorkerServiceServicer_to_server"))
        method = pb.DESCRIPTOR.services_by_name["WorkerService"].methods_by_name["Connect"]
        self.assertTrue(method.client_streaming)
        self.assertTrue(method.server_streaming)

    def test_ac_035_07_every_message_makes_the_round_trip(self):
        messages = [
            pb.Register(worker_id="w", task_types=["csv.process", "image.resize"], concurrency=4, version="0.1.0"),
            pb.Registered(worker_id="w", heartbeat_interval_seconds=10),
            pb.Heartbeat(worker_id="w", running=3),
            assignment(),
            pb.Progress(task_id=TASK_ID, percent=50, message="half"),
            result(),
            pb.Cancel(task_id=TASK_ID, reason="cancelled by the client"),
            pb.Draining(worker_id="w"),
            pb.Shutdown(grace_seconds=25),
        ]
        for message in messages:
            with self.subTest(message=type(message).__name__):
                again = type(message).FromString(message.SerializeToString())
                self.assertEqual(message, again)

    def test_ac_035_07_the_envelopes_carry_one_member(self):
        up = pb.WorkerMessage(result=result())
        self.assertEqual("result", pb.WorkerMessage.FromString(up.SerializeToString()).WhichOneof("msg"))
        down = pb.GatewayMessage(assignment=assignment())
        self.assertEqual("assignment", pb.GatewayMessage.FromString(down.SerializeToString()).WhichOneof("msg"))

    def test_ac_035_03_the_outcome_values(self):
        values = {v.name: v.number for v in pb.Result.Outcome.DESCRIPTOR.values}
        self.assertEqual(
            {
                "OUTCOME_UNSPECIFIED": 0,
                "OUTCOME_SUCCESS": 1,
                "OUTCOME_RETRYABLE_ERROR": 2,
                "OUTCOME_PERMANENT_ERROR": 3,
                "OUTCOME_CANCELLED": 4,
            },
            values,
        )
        self.assertEqual(pb.Result.OUTCOME_UNSPECIFIED, pb.Result(task_id="t").outcome)

    def test_ac_035_08_python_reads_the_assignment_that_go_wrote(self):
        golden = (TESTDATA / "assignment.bin").read_bytes()
        self.assertEqual(assignment(), pb.Assignment.FromString(golden))
        self.assertEqual(golden, assignment().SerializeToString(deterministic=True))

    def test_ac_035_08_the_result_that_go_reads_is_the_one_python_writes(self):
        path = TESTDATA / "result.bin"
        written = result().SerializeToString(deterministic=True)
        if os.environ.get("UPDATE_GOLDEN"):
            path.write_bytes(written)
        self.assertEqual(path.read_bytes(), written, "run with UPDATE_GOLDEN=1 to write the file again on purpose")


if __name__ == "__main__":
    unittest.main()
