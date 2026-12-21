"""Verification of spec 037: the project, the checks, the image and the documents of the Python worker."""

import re
import tomllib
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
PROJECT = ROOT / "workers" / "python"
DOCKERFILE = ROOT / "deploy" / "docker" / "python-worker.Dockerfile"


def read(relative):
    return (ROOT / relative).read_text(encoding="utf-8")


class PythonProjectTest(unittest.TestCase):
    def test_ac_037_01_it_is_a_uv_project_for_python_314_with_a_lock_file(self):
        project = tomllib.loads((PROJECT / "pyproject.toml").read_text(encoding="utf-8"))
        self.assertEqual(project["project"]["name"], "aion-worker")
        self.assertIn("3.14", project["project"]["requires-python"])
        for requirement in project["project"]["dependencies"] + project["dependency-groups"]["dev"]:
            self.assertRegex(requirement, r"==\d", f"{requirement} is pinned")
        self.assertTrue((PROJECT / "uv.lock").is_file())
        self.assertTrue((PROJECT / "aion_worker" / "py.typed").is_file())
        self.assertTrue(project["tool"]["mypy"]["strict"])
        self.assertIn("--cov-fail-under=80", project["tool"]["pytest"]["ini_options"]["addopts"])
        self.assertIn("aion_worker/gen/*", project["tool"]["coverage"]["run"]["omit"])
        self.assertIn("aion_worker/gen", project["tool"]["ruff"]["extend-exclude"])

    def test_ac_037_01_make_runs_the_checks_and_ci_has_a_job(self):
        makefile = read("Makefile")
        self.assertRegex(makefile, r"(?m)^lint:.*lint-python")
        self.assertRegex(makefile, r"(?m)^test:.*\n(?:\t.*\n)*?\t@\$\(MAKE\) --no-print-directory test-python")
        lint = re.search(r"(?ms)^lint-python:.*?\n\n", makefile).group(0)
        for command in ("lock --check", "ruff check", "ruff format --check", "mypy"):
            self.assertIn(command, lint)
        self.assertRegex(re.search(r"(?ms)^test-python:.*?\n\n", makefile).group(0), r"pytest")
        self.assertRegex(makefile, r"UV_VERSION := 0\.14\.0")
        ci = read(".github/workflows/ci.yml")
        job = re.search(r"(?ms)^  lint-python:\n(.*?)(?=^  \S+:\n|\Z)", ci)
        self.assertIsNotNone(job, "the job lint-python")
        self.assertIn("make lint-python", job.group(1))
        self.assertIn("make test-python", job.group(1))
        self.assertRegex(makefile, r"(?m)^test-integration: python-env")

    def test_ac_037_13_the_image_is_pinned_non_root_and_without_build_tools(self):
        lines = DOCKERFILE.read_text(encoding="utf-8").splitlines()
        stages = [(i, line) for i, line in enumerate(lines) if line.startswith("FROM ")]
        self.assertEqual(len(stages), 2, "a build stage and the final one")
        for index, line in stages:
            match = re.fullmatch(r"FROM (\S+)@sha256:[0-9a-f]{64}(?: AS \w+)?", line)
            self.assertIsNotNone(match, line)
            self.assertEqual(lines[index - 1], "# python:3.14.11-slim-trixie", "the tag is written above")
        final = "\n".join(lines[stages[1][0] :])
        self.assertNotIn("uv", final.replace("/opt/venv", ""))
        self.assertNotIn("pip", final)
        self.assertIn("USER 65532:65532", final)
        self.assertIn('ENTRYPOINT ["/opt/venv/bin/python", "-m", "aion_worker"]', final)
        build = "\n".join(lines[: stages[1][0]])
        self.assertIn("--frozen", build)
        self.assertIn("--no-dev", build)
        self.assertIn("uv==0.14.0", build)

    def test_ac_037_13_make_images_builds_both_images(self):
        images = re.search(r"(?ms)^images:.*?\n\n", read("Makefile")).group(0)
        self.assertIn("deploy/docker/aion.Dockerfile", images)
        self.assertIn("deploy/docker/python-worker.Dockerfile -t aion-grid/python-worker:dev", images)

    def test_ac_037_15_the_documents_describe_the_worker(self):
        readme = read("docs/REFERENCE.md")
        for name in (
            "AION_GATEWAY_ADDR", "AION_WORKER_ID", "AION_WORKER_CONCURRENCY", "AION_HANDLER_MODULES", "@handler",
            "make python-env", "python -m aion_worker",
        ):
            self.assertIn(name, readme, name)
        architecture = read("docs/ARCHITECTURE.md")
        section = re.search(r"(?s)### 8\.4.*?### 8\.5", architecture).group(0)
        for text in ("spec 037", "ADR-0131", "ADR-0133"):
            self.assertIn(text, section)
        example = read(".env.example")
        for name in ("AION_GATEWAY_ADDR", "AION_WORKER_ID", "AION_HANDLER_MODULES"):
            self.assertRegex(example, rf"(?m)^# {name}=", name)
        self.assertRegex(read("docs/SPEC.md"), r"(?s)## 12\..*AION_HANDLER_MODULES.*## 13\.")


if __name__ == "__main__":
    unittest.main()
