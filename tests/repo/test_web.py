"""Verification of spec 042: the dependencies, targets, jobs and documents of the dashboard."""

import json
import re
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
FREE = {"MIT", "ISC", "Apache-2.0"}


def read(relative):
    return (ROOT / relative).read_text(encoding="utf-8")


def package():
    return json.loads(read("web/package.json"))


class WebTest(unittest.TestCase):
    def test_ac_042_01_exact_versions_and_lock(self):
        content = package()
        for group in ("dependencies", "devDependencies"):
            for name, version in content[group].items():
                self.assertRegex(version, r"^\d+\.\d+\.\d+$", name)
        self.assertRegex(content["packageManager"], r"^pnpm@\d+\.\d+\.\d+$")
        self.assertIn("lockfileVersion", read("web/pnpm-lock.yaml"))

    def test_ac_042_01_free_licences(self):
        modules = ROOT / "web" / "node_modules"
        if not modules.is_dir():
            self.skipTest("run `make web-env` first")
        content = package()
        for name in [*content["dependencies"], *content["devDependencies"]]:
            licence = json.loads(read(f"web/node_modules/{name}/package.json"))["license"]
            self.assertIn(licence, FREE, name)

    def test_ac_042_02_the_client_is_generated_and_checked(self):
        schema = read("web/src/lib/api/schema.d.ts")
        for path in re.findall(r"(?m)^  (/\S+):$", read("api/openapi.yaml")):
            self.assertIn(f'"{path}": {{', schema, path)
        makefile = read("Makefile")
        check = makefile[makefile.index("\ncheck-generate:") :]
        self.assertIn("web/src/lib/api/schema.d.ts", check)

    def test_ac_042_03_make_and_ci_run_the_web(self):
        makefile = read("Makefile")
        self.assertRegex(makefile, r"(?m)^lint:.* lint-web ")
        self.assertIn("--no-print-directory test-web\n", makefile)
        workflow = read(".github/workflows/ci.yml")
        for command in ("make lint-web", "make test-web", "make test-web-image"):
            self.assertRegex(workflow, rf"(?m)^      - run: {command}$")
        for part in ("eslint .", "prettier --check .", "tsc --noEmit"):
            self.assertIn(part, package()["scripts"]["lint"])
        self.assertIn('"strict": true', read("web/tsconfig.json"))

    def test_ac_042_11_the_documents_describe_the_dashboard(self):
        expected = {
            "docs/REFERENCE.md": ("make dev-web", "aion-grid/web:dev", "AION_WEB_API_URL", "http://localhost:5173"),
            "docs/ARCHITECTURE.md": ("spec 042, ADR-0139",),
            ".env.example": ("AION_WEB_API_URL", "AION_WEB_HYDRA_URL"),
        }
        for document, texts in expected.items():
            content = read(document)
            for text in texts:
                self.assertIn(text, content, f"{document}: {text}")


if __name__ == "__main__":
    unittest.main()
