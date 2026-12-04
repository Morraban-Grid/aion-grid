"""Verification of spec 004: the checks that can run locally."""

import json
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
                shutil.copytree(ROOT, copy, ignore=shutil.ignore_patterns(".git", "bin"))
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

    def test_ac_004_06_renovate_config(self):
        config = json.loads((ROOT / ".github" / "renovate.json").read_text(encoding="utf-8"))
        self.assertIn("config:recommended", config["extends"])
        self.assertIn("group:allNonMajor", config["extends"])
        self.assertEqual(config["schedule"], ["before 6am on monday"])
        pattern = config["customManagers"][0]["matchStrings"][0].replace("(?<", "(?P<")
        makefile = (ROOT / "Makefile").read_text(encoding="utf-8")
        self.assertEqual(
            {m["depName"]: m["currentValue"] for m in re.finditer(pattern, makefile)},
            {
                "github.com/golangci/golangci-lint/v2": "v2.15.0",
                "github.com/fe3dback/go-arch-lint": "v1.19.3",
            },
        )


if __name__ == "__main__":
    unittest.main()
