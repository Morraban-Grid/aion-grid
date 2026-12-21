"""Verification of spec 039: the documents of image.resize."""

import re
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]


def read(relative):
    return (ROOT / relative).read_text(encoding="utf-8")


class ImageResizeDocumentsTest(unittest.TestCase):
    def test_ac_039_15_the_documents_describe_the_task_type(self):
        readme = read("docs/REFERENCE.md")
        for text in (
            "#### `image.resize`", '"type": "image.resize"', "allow_upscale", "stretch", "result.jpg",
            "source_width", "40 million pixels",
        ):
            self.assertIn(text, readme, text)
        section = re.search(r"(?s)### 8\.4.*?### 8\.5", read("docs/ARCHITECTURE.md")).group(0)
        for text in ("spec 039", "ADR-0136"):
            self.assertIn(text, section)
        self.assertRegex(read("docs/SPEC.md"), r"`image\.resize`.*ADR-0136")


if __name__ == "__main__":
    unittest.main()
