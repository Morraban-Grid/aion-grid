"""Verification of spec 004: the checks that can run locally."""

import os
import re
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
MODULE = "github.com/Morraban-Grid/aion-grid"
WORKFLOWS = ROOT / ".github" / "workflows"
# file to add -> import that breaks a rule of section 7.4
VIOLATIONS = {
    "internal/tasks/domain/bad.go": f"{MODULE}/internal/tasks/app",
    "internal/tasks/app/bad.go": f"{MODULE}/internal/scheduling/domain",
    "internal/audit/domain/bad.go": f"{MODULE}/internal/shared/config",
    "internal/identity/app/bad.go": f"{MODULE}/internal/identity/adapters",
}


def make(target, cwd):
    env = {k: v for k, v in os.environ.items() if not k.startswith(("GIT_", "MAKE", "MFLAGS"))}
    return subprocess.run(
        ["make", target], cwd=cwd, env=env, capture_output=True, text=True, timeout=1200
    )


class CiTest(unittest.TestCase):
    def test_ac_004_02_violation_detected(self):
        for relative, imported in VIOLATIONS.items():
            with self.subTest(file=relative), tempfile.TemporaryDirectory() as directory:
                copy = Path(directory) / "repo"
                shutil.copytree(ROOT, copy, ignore=shutil.ignore_patterns(".git", "bin", "node_modules", "dist"))
                package = Path(relative).parent.name
                (copy / relative).write_text(
                    f'package {package}\n\nimport _ "{imported}"\n', encoding="utf-8"
                )
                result = make("lint-arch", copy)
                output = result.stdout + result.stderr
                self.assertNotEqual(result.returncode, 0, output)
                self.assertIn("bad.go", output)

    def test_ac_004_03_lint_passes(self):
        result = make("lint", ROOT)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_ac_004_04_pinned_and_least_privilege(self):
        for name in ("ci.yml", "release.yml"):
            text = (WORKFLOWS / name).read_text(encoding="utf-8")
            with self.subTest(workflow=name):
                self.assertRegex(text, r"(?m)^permissions:$")
                self.assertNotIn("write-all", text)
                self.assertNotIn("-latest", text)
                actions = re.findall(r"uses:\s*(\S+)", text)
                self.assertTrue(actions)
                for action in actions:
                    self.assertRegex(action, r"@[0-9a-f]{40}$")
        for path in (ROOT / "Makefile", WORKFLOWS / "ci.yml"):
            for tool in re.findall(r"github\.com/\S+@\S+", path.read_text(encoding="utf-8")):
                self.assertRegex(tool, r"@v\d+\.\d+\.\d+$")


class CoverageGateTest(unittest.TestCase):
    def test_ac_007_08_coverage_gate(self):
        with tempfile.TemporaryDirectory() as directory:
            copy = Path(directory) / "repo"
            shutil.copytree(ROOT, copy, ignore=shutil.ignore_patterns(".git", "bin", "node_modules", "dist"))
            # Enough untested statements to take the gate below 80% however much code the modules have.
            body = "".join(f"\tx += {n}\n" for n in range(3000))
            (copy / "internal/audit/domain/bad.go").write_text(
                f"package domain\n\n// Untested has no test.\nfunc Untested() (x int) {{\n{body}\treturn x\n}}\n",
                encoding="utf-8",
            )
            result = make("coverage", copy)
            self.assertNotEqual(result.returncode, 0, result.stdout + result.stderr)
            self.assertIn("below the required 80%", result.stdout)


class GeneratedCodeTest(unittest.TestCase):
    def test_ac_008_08_stale_generated_code(self):
        workflow = (ROOT / ".github/workflows/ci.yml").read_text(encoding="utf-8")
        self.assertIn("make check-generate", workflow)
        with tempfile.TemporaryDirectory() as directory:
            copy = Path(directory) / "repo"
            shutil.copytree(ROOT, copy, ignore=shutil.ignore_patterns(".git", "bin", "node_modules", "dist"))
            current = make("check-generate", copy)
            self.assertEqual(current.returncode, 0, current.stdout + current.stderr)
            queries = copy / "db/queries/tasks.sql"
            queries.write_text(
                queries.read_text(encoding="utf-8")
                + "\n-- name: CountTasks :one\nselect count(*) from tasks;\n",
                encoding="utf-8",
            )
            stale = make("check-generate", copy)
            self.assertNotEqual(stale.returncode, 0, stale.stdout + stale.stderr)


class ContractCodeTest(unittest.TestCase):
    def test_ac_009_01_stale_contract_code(self):
        with tempfile.TemporaryDirectory() as directory:
            copy = Path(directory) / "repo"
            shutil.copytree(ROOT, copy, ignore=shutil.ignore_patterns(".git", "bin", "node_modules", "dist"))
            contract = copy / "api/openapi.yaml"
            text = contract.read_text(encoding="utf-8")
            anchor = "  schemas:\n"
            self.assertIn(anchor, text)
            contract.write_text(
                text.replace(anchor, anchor + "    Added:\n      type: object\n", 1), encoding="utf-8"
            )
            stale = make("check-generate", copy)
            self.assertNotEqual(stale.returncode, 0, stale.stdout + stale.stderr)
            self.assertIn("Added", stale.stdout)


if __name__ == "__main__":
    unittest.main()
