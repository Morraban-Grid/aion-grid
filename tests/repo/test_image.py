"""Verification of spec 016: what can be checked without building the image."""

import re
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
DOCKERFILE = ROOT / "deploy" / "docker" / "aion.Dockerfile"
CI = ROOT / ".github" / "workflows" / "ci.yml"


class ImageTest(unittest.TestCase):
    def test_ac_016_07_pinned(self):
        lines = DOCKERFILE.read_text(encoding="utf-8").splitlines()
        stages = [(i, line) for i, line in enumerate(lines) if line.startswith("FROM ")]
        self.assertEqual(len(stages), 2, "a build stage and the final one")
        for index, line in stages:
            with self.subTest(line=line):
                match = re.fullmatch(r"FROM (\S+)@sha256:[0-9a-f]{64}(?: AS \w+)?", line)
                self.assertIsNotNone(match, line)
                self.assertNotIn("latest", match.group(1))
                self.assertEqual(lines[index - 1], f"# {match.group(1)}", "the tag is written above")
        self.assertIn("gcr.io/distroless/static-debian13:nonroot@", lines[stages[1][0]])
        self.assertIn("USER 65532:65532", lines)
        self.assertIn('ENTRYPOINT ["/aion"]', lines)
        self.assertFalse([line for line in lines if line.startswith(("ENV ", "CMD ", "HEALTHCHECK"))])

    def test_ac_016_08_ci_job(self):
        text = CI.read_text(encoding="utf-8")
        match = re.search(r"(?ms)^  image:\n(.*?)(?=^  \S+:\n|\Z)", text)
        self.assertIsNotNone(match, "the job image")
        job = match.group(1)
        self.assertIn("make images", job)
        self.assertRegex(job, r"uses: aquasecurity/trivy-action@[0-9a-f]{40}")
        self.assertIn("image-ref: aion-grid/aion:dev", job)
        self.assertRegex(job, r"severity: ['\"]?CRITICAL['\"]?\n")
        self.assertRegex(job, r"exit-code: ['\"]?1['\"]?")
        self.assertRegex(job, r"ignore-unfixed: ['\"]?true['\"]?")

    def test_dockerignore_sends_only_the_build_inputs(self):
        lines = (ROOT / ".dockerignore").read_text(encoding="utf-8").splitlines()
        self.assertEqual(lines[0], "*")
        kept = {line[1:] for line in lines if line.startswith("!")}
        python = {f"workers/python/{name}" for name in ("pyproject.toml", "uv.lock", "README.md", "aion_worker")}
        self.assertEqual(kept, {"go.mod", "go.sum", "cmd", "internal", "db", "api"} | python)


if __name__ == "__main__":
    unittest.main()
