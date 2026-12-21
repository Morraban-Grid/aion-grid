"""Verification of spec 036: the documents and the env files that describe the gateway."""

import re
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]


def read(relative):
    return (ROOT / relative).read_text(encoding="utf-8")


class GatewayDocsTest(unittest.TestCase):
    def test_ac_036_18_the_documents_describe_the_gateway(self):
        for name in ("AION_GATEWAY_TOKEN", "AION_GATEWAY_GRPC_ADDR", "AION_GATEWAY_CONCURRENCY"):
            for document in ("docs/REFERENCE.md", "docs/SPEC.md"):
                self.assertIn(name, read(document), f"{name} in {document}")
        for document in ("docs/REFERENCE.md", "docs/ARCHITECTURE.md"):
            text = read(document)
            self.assertIn("50061", text, document)
            self.assertIn("50051", text, document)
        architecture = read("docs/ARCHITECTURE.md")
        section = re.search(r"(?s)### 8\.4.*?### 8\.5", architecture).group(0)
        self.assertIn("AION_GATEWAY_TOKEN", section)
        self.assertIn("ADR-0128", section)
        self.assertNotIn("confirmed in spec 036", architecture)
        self.assertRegex(read("docs/SPEC.md"), r"(?s)## 12\..*AION_GATEWAY_GRPC_ADDR.*## 13\.")

    def test_ac_036_18_the_env_files_have_the_gateway_settings(self):
        example = read(".env.example")
        self.assertRegex(example, r"(?m)^# AION_GATEWAY_TOKEN=")
        self.assertRegex(example, r"(?m)^# AION_GATEWAY_GRPC_ADDR=")
        self.assertRegex(example, r"(?m)^# AION_GATEWAY_CONCURRENCY=  # default: 100$")
        self.assertRegex(read("deploy/compose/generate-env.sh"), r"(?m)^add AION_GATEWAY_TOKEN \d+$")


if __name__ == "__main__":
    unittest.main()
