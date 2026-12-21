"""Verification of spec 040: the documents of the dashboard users."""

import re
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]


def read(relative):
    return (ROOT / relative).read_text(encoding="utf-8")


class UsersDocumentsTest(unittest.TestCase):
    def test_ac_040_12_the_documents_describe_the_users(self):
        readme = read("docs/REFERENCE.md")
        for text in ("aion admin create --email", "/api/v1/users", "12 to 128", "last active admin"):
            self.assertIn(text, readme, text)
        self.assertRegex(read("docs/ARCHITECTURE.md"), r"spec 040.*ADR-0137")
        self.assertRegex(read("docs/SPEC.md"), r"(?m)^\| GET/POST \| `/users` \| admin \|.*ADR-0137")
        contract = read("api/openapi.yaml")
        for path in ("  /users:", "  /users/{id}:"):
            self.assertRegex(contract, rf"(?m)^{re.escape(path)}$")


if __name__ == "__main__":
    unittest.main()
