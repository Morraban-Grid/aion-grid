"""Verification of spec 001: the baseline is split verbatim into the documentation layout."""

import hashlib
import json
import os
import re
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
BASELINE = ROOT / "docs" / "AION-GRID-DESIGN.md"
BASELINE_SHA256 = "015871e519dcc8bae9a705fac6672b629a267213881ea8d174d1bb8fd1ab414a"

DOCUMENTS = {
    "docs/constitution.md": [1, 2],
    "docs/SPEC.md": [1, 3, 4, 5, 6, 9, 10, 11, 12, 13],
    "docs/ARCHITECTURE.md": [7, 8, 14, 16, 17, 18],
    "docs/TESTING.md": [15],
    "docs/CONTRIBUTING.md": [19, 20],
    "docs/ROADMAP.md": [22, 23],
}
# target -> (heading that precedes the code block, position of the block under that heading)
APPENDIX_FILES = {
    "CLAUDE.md": ("## Appendix A", 0),
    ".claude/settings.json": ("### B.1", 0),
    ".githooks/commit-msg": ("### B.2", 0),
}
TEMPLATES = {
    "specs/_templates/spec.md": ("### 20.3", 0),
    "specs/_templates/plan.md": ("### 20.4", 0),
    "specs/_templates/tasks.md": ("### 20.5", 0),
    "docs/adr/_template.md": ("### 20.6", 0),
}
ADR_COUNT = 69


def read(path):
    return path.read_bytes().decode("utf-8")


def outline(text):
    """Return (lines, headings, blocks); headings and blocks ignore fenced content correctly."""
    lines = text.split("\n")
    headings, blocks, fence, start = [], [], None, 0
    for number, line in enumerate(lines):
        match = re.match(r"(`{3,})", line)
        if fence is None:
            if match:
                fence, start = match.group(1), number + 1
            elif re.match(r"#{1,6} ", line):
                headings.append((number, line))
        elif match and len(match.group(1)) >= len(fence) and line.strip("`") == "":
            blocks.append((start, "\n".join(lines[start:number]) + "\n"))
            fence = None
    return lines, headings, blocks


def section(text, number):
    lines, headings, _ = outline(text)
    level_two = [(at, title) for at, title in headings if title.startswith("## ")]
    for index, (at, title) in enumerate(level_two):
        if title.startswith(f"## {number}. "):
            end = level_two[index + 1][0] if index + 1 < len(level_two) else len(lines)
            body = "\n".join(lines[at:end]).rstrip()
            return body.removesuffix("---").rstrip()
    raise AssertionError(f"section {number} not found")


def code_block(text, heading, position):
    _, headings, blocks = outline(text)
    at = next(at for at, title in headings if title.startswith(heading))
    return [body for start, body in blocks if start > at][position]


def expected_adrs(text):
    adrs = {}
    for row in re.findall(r"^\| (\d{4}) \|(.*)\|$", section(text, 21), re.MULTILINE):
        number, cells = row
        decision, rationale, rejected = (cell.strip() for cell in cells.split("|"))
        slug = re.sub(r"[^a-z0-9]+", "-", decision.lower()).strip("-")
        adrs[f"{number}-{slug}.md"] = (
            f"# ADR-{number} — {decision}\n"
            "Status: Accepted\n"
            "Date: 2026-12-02\n"
            f"## Context\n{rationale}\n"
            f"## Decision\n{decision}\n"
            f"## Alternatives considered\n{rejected}\n"
            "## Consequences\nNot recorded in the baseline.\n"
        )
    return adrs


class BootstrapTest(unittest.TestCase):
    def assert_file(self, relative, expected):
        with self.subTest(file=relative):
            self.assertEqual((ROOT / relative).read_bytes(), expected.encode("utf-8"))

    def test_ac_001_01_target_files_exist(self):
        for relative in [*DOCUMENTS, *APPENDIX_FILES, *TEMPLATES, "docs/AION-GRID-DESIGN.md"]:
            with self.subTest(file=relative):
                self.assertTrue((ROOT / relative).is_file())

    def test_ac_001_02_baseline_unchanged(self):
        self.assertEqual(hashlib.sha256(BASELINE.read_bytes()).hexdigest(), BASELINE_SHA256)
        self.assertFalse((ROOT / "AION-GRID-DESIGN.md").exists())

    @unittest.skipUnless(os.environ.get("BOOTSTRAP_CHECK") == "1", "one-time bootstrap check")
    def test_ac_001_03_documents_match_sections(self):
        text = read(BASELINE)
        for relative, numbers in DOCUMENTS.items():
            self.assert_file(relative, "\n\n".join(section(text, n) for n in numbers) + "\n")

    def test_ac_001_04_appendix_files_match(self):
        text = read(BASELINE)
        for relative, (heading, position) in APPENDIX_FILES.items():
            self.assert_file(relative, code_block(text, heading, position))
        json.loads(read(ROOT / ".claude" / "settings.json"))

    def test_ac_001_05_templates_match(self):
        text = read(BASELINE)
        for relative, (heading, position) in TEMPLATES.items():
            self.assert_file(relative, code_block(text, heading, position))

    def test_ac_001_06_adrs_match_index(self):
        expected = expected_adrs(read(BASELINE))
        self.assertEqual(
            [name[:4] for name in sorted(expected)],
            [f"{n:04d}" for n in range(1, ADR_COUNT + 1)],
        )
        names = [p.name for p in (ROOT / "docs" / "adr").glob("*.md") if p.name != "_template.md"]
        # ADRs recorded after the bootstrap (0070 onwards) are allowed.
        original = sorted(n for n in names if not n[:4].isdigit() or int(n[:4]) <= ADR_COUNT)
        self.assertEqual(original, sorted(expected))
        for name, content in expected.items():
            # A later ADR may supersede an original one, which only changes its status.
            actual = re.sub(
                r"^Status: Superseded by ADR-\d{4}$",
                "Status: Accepted",
                read(ROOT / "docs" / "adr" / name),
                flags=re.MULTILINE,
            )
            with self.subTest(file=name):
                self.assertEqual(actual, content)


if __name__ == "__main__":
    unittest.main()
