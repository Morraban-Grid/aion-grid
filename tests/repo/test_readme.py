"""Verification of spec 062: the front page, the reference and the release configuration."""

import json
import re
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
README = ROOT / "README.md"
REFERENCE = ROOT / "docs" / "REFERENCE.md"
NOT_IN_1_0 = "## What is not in 1.0"
# What 1.0 does not do: it may only appear in the section that says so.
FORBIDDEN = re.compile(r"kubernetes|minikube|k8s|\btraces?\b|tracing|central(ised|ized)? logs?|load tests?|NFR-\d+", re.I)
# The sections of the old README, which the reference must keep.
OLD_HEADINGS = [
    "Requirements", "Setup", "Commands", "Local dependencies", "Running a role", "API", "Publishing tasks",
    "Cron schedules", "Audit log and retention", "Queues and workers", "Real-time events",
    "The contract of the Python workers", "The gateway of the Python workers", "The Python worker",
    "`csv.process`", "`image.resize`", "Running tasks", "Files of tasks", "Dashboard users",
    "Login of the dashboard", "The dashboard", "Logging in to the dashboard", "Tasks and queues in the dashboard",
    "Rate limit", "Getting a token", "Container image", "Database", "Documentation", "License",
]


def section(text, heading):
    found = re.search(rf"(?ms)^{re.escape(heading)}\n(.*?)(?=^## |\Z)", text)
    return found.group(1) if found else None


def links(path):
    """The relative targets of the links and images of a Markdown file."""
    targets = re.findall(r"\]\(([^)\s]+)\)", path.read_text(encoding="utf-8"))
    return [t.split("#")[0] for t in targets if not re.match(r"[a-z]+:", t) and t.split("#")[0]]


class ReadmeTest(unittest.TestCase):
    def setUp(self):
        self.text = README.read_text(encoding="utf-8")

    def test_ac_062_01_the_front_page_has_its_parts(self):
        self.assertIn("```mermaid", self.text)
        for heading in ("## Demo", "## What 1.0 includes", NOT_IN_1_0):
            self.assertIn(heading + "\n", self.text)
        images = sorted((ROOT / "docs" / "images").glob("*.png"))
        self.assertGreaterEqual(len(images), 3)
        for image in images:
            self.assertIn(f"docs/images/{image.name}", self.text)
        self.assertLess(len(self.text.splitlines()), 200)

    def test_ac_062_01_the_links_exist(self):
        for path in (README, REFERENCE):
            for target in links(path):
                with self.subTest(file=path.name, link=target):
                    self.assertTrue((path.parent / target).exists(), target)

    def test_ac_062_02_nothing_is_promised_that_is_not_there(self):
        outside = self.text.replace(section(self.text, NOT_IN_1_0) or "", "")
        self.assertIsNotNone(section(self.text, NOT_IN_1_0))
        self.assertIsNone(FORBIDDEN.search(outside), FORBIDDEN.search(outside))
        reference = REFERENCE.read_text(encoding="utf-8")
        self.assertIsNone(FORBIDDEN.search(reference), FORBIDDEN.search(reference))

    def test_ac_062_03_the_demo_uses_what_exists(self):
        makefile = (ROOT / "Makefile").read_text(encoding="utf-8")
        targets = set(re.findall(r"(?m)^([a-z][a-z-]*):", makefile))
        demo = section(self.text, "## Demo")
        commands = re.findall(r"(?m)^\s*make ([a-z-]+)", demo)
        self.assertIn("up", commands)
        for command in commands:
            self.assertIn(command, targets)
        compose = (ROOT / "deploy" / "compose" / "docker-compose.yml").read_text(encoding="utf-8")
        self.assertIn("127.0.0.1:5173:", compose)
        self.assertIn("http://localhost:5173", demo)
        self.assertIn("AION_GRAFANA_PORT:-3000", compose)
        self.assertIn("http://localhost:3000", demo)

    def test_ac_062_04_the_next_release_is_1_0_0(self):
        # 1.0.0 is published: the manifest says so and the forced version is gone, so that the next ones follow the
        # commits again (ADR-0145).
        config = json.loads((ROOT / "release-please-config.json").read_text(encoding="utf-8"))
        self.assertNotIn("release-as", config["packages"]["."])
        manifest = json.loads((ROOT / ".release-please-manifest.json").read_text(encoding="utf-8"))
        self.assertEqual(manifest["."], "1.0.0")

    def test_ac_062_05_the_reference_keeps_every_section(self):
        headings = {h.strip() for h in re.findall(r"(?m)^#{2,4} (.+)$", REFERENCE.read_text(encoding="utf-8"))}
        for heading in OLD_HEADINGS:
            with self.subTest(heading=heading):
                self.assertIn(heading, headings)


if __name__ == "__main__":
    unittest.main()
