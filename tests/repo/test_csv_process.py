"""Verification of spec 038: the documents of csv.process."""

import re
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]


def read(relative):
    return (ROOT / relative).read_text(encoding="utf-8")


class CsvProcessDocumentsTest(unittest.TestCase):
    def test_ac_038_15_the_documents_describe_the_task_type(self):
        readme = read("docs/REFERENCE.md")
        for text in (
            "csv.process", '"input": "s3://', '"group_by"', '"aggregations"', "on_invalid", "result.csv",
            "rows_invalid", "AION_S3_ENDPOINT", "AION_MAX_FILE",
        ):
            self.assertIn(text, readme, text)
        section = re.search(r"(?s)### 8\.4.*?### 8\.5", read("docs/ARCHITECTURE.md")).group(0)
        for text in ("spec 038", "ADR-0134", "ADR-0135"):
            self.assertIn(text, section)
        self.assertRegex(read("docs/SPEC.md"), r"`csv\.process`.*ADR-0134")
        self.assertIn("The Python worker also reads the AION_S3_", read(".env.example"))


if __name__ == "__main__":
    unittest.main()
