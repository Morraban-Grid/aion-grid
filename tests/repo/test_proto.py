"""Verification of spec 035: the tools around the worker contract."""

import re
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]


def read(relative):
    return (ROOT / relative).read_text(encoding="utf-8")


class ProtoTest(unittest.TestCase):
    def test_ac_035_04_buf_lint_runs_in_make_and_in_ci(self):
        buf = read("buf.yaml")
        self.assertIn("STANDARD", buf)
        for rule in ("RPC_REQUEST_STANDARD_NAME", "RPC_RESPONSE_STANDARD_NAME"):
            self.assertIn(rule, buf)
        self.assertEqual(2, len(re.findall(r"_STANDARD_NAME", buf)), "only the two rules of ADR-0126 are off")
        makefile = read("Makefile")
        self.assertRegex(makefile, r"(?m)^lint:.*lint-proto")
        self.assertRegex(makefile, r"(?m)^lint-proto:.*\n\t.*BUF.* lint")
        self.assertIn("make lint-proto", read(".github/workflows/ci.yml"))

    def test_ac_035_05_buf_breaking_runs_against_main(self):
        self.assertRegex(read("buf.yaml"), r"(?s)breaking:\s*\n\s*use:\s*\n\s*- FILE")
        makefile = read("Makefile")
        self.assertRegex(makefile, r"(?m)^breaking-proto:")
        self.assertIn(".git#ref=refs/remotes/origin/main", makefile)
        ci = read(".github/workflows/ci.yml")
        self.assertIn("make breaking-proto", ci)
        self.assertIn("fetch-depth: 0", ci)
        self.assertIn("origin/main:proto/aion/worker/v1/worker.proto", makefile)

    def test_ac_035_06_generation_is_checked(self):
        makefile = read("Makefile")
        generate = re.search(r"(?ms)^generate:.*?\n\n", makefile).group(0)
        check = re.search(r"(?ms)^check-generate:.*?(\n\n|\Z)", makefile).group(0)
        for target in (generate, check):
            self.assertIn("proto/generate-python.sh", target)
            self.assertIn("$(BUF)", target)
        self.assertIn("make check-generate", read(".github/workflows/ci.yml"))
        self.assertIn("test-proto", re.search(r"(?ms)^test:.*?\n\n", makefile).group(0))

    def test_ac_035_10_the_tool_versions_are_fixed(self):
        makefile = read("Makefile")
        for fixed in (
            "github.com/bufbuild/buf/cmd/buf@v1.76.0",
            "google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.12",
            "google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.6.2",
            "grpcio-tools==1.86.1",
        ):
            self.assertIn(fixed, makefile)
        self.assertNotIn("@latest", makefile)

    def test_ac_035_12_the_spec_shows_the_real_contract(self):
        spec = read("docs/SPEC.md")
        section = spec[spec.index("## 11. gRPC contract") : spec.index("## 12.")]
        for value in ("OUTCOME_SUCCESS", "OUTCOME_RETRYABLE_ERROR", "OUTCOME_PERMANENT_ERROR", "OUTCOME_CANCELLED"):
            self.assertIn(value, section)
        proto = read("proto/aion/worker/v1/worker.proto")
        for value in ("OUTCOME_UNSPECIFIED", "rpc Connect(stream WorkerMessage) returns (stream GatewayMessage);"):
            self.assertIn(value, proto)
        self.assertIn("compatible", read("docs/REFERENCE.md"))
        self.assertIn("worker.proto", read("docs/ARCHITECTURE.md"))


if __name__ == "__main__":
    unittest.main()
