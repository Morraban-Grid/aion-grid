"""Verification of spec 003: Git hooks and Claude settings."""

import json
import os
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
HOOKS = ["commit-msg", "pre-commit"]
TRAILERS = [
    "Co-Authored-By: Claude <someone@example.com>",
    "co-authored-by: Assistant <noreply@anthropic.com>",
    "Generated with [Claude Code](https://claude.com/claude-code)",
    "Claude-Session: https://example.com/session",
]
KEPT = "feat: subject line\n\nBody line.\nCo-Authored-By: Jane Doe <jane@example.com>\n"
MESSAGE = KEPT + "".join(f"{trailer}\n" for trailer in TRAILERS)
# Assembled at run time so that no file of the repository contains a secret.
FAKE_SECRET = "ghp_" + "x7Qm2LpR9vTz4KbN8sWd" + "3FhJ6yGc1AeU5oPi"
INSTALL = "go install github.com/zricethezav/gitleaks/v8@v8.30.1"


def environment(**extra):
    """The process environment without Git or make state, and without user Git settings."""
    env = {k: v for k, v in os.environ.items() if not k.startswith(("GIT_", "MAKE", "MFLAGS"))}
    return {**env, "GIT_CONFIG_GLOBAL": os.devnull, "GIT_CONFIG_NOSYSTEM": "1", **extra}


class HookTest(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.repo = Path(directory.name) / "repo"
        self.repo.mkdir()
        shutil.copy(ROOT / "Makefile", self.repo)
        shutil.copytree(ROOT / ".githooks", self.repo / ".githooks")
        for hook in (self.repo / ".githooks").iterdir():
            hook.chmod(0o644)  # make setup must be what makes them executable
        self.git("init", "-q")
        self.git("config", "user.name", "Test")
        self.git("config", "user.email", "test@example.com")

    def run_in_repo(self, *command, **env):
        return subprocess.run(
            command, cwd=self.repo, env=environment(**env),
            capture_output=True, text=True, timeout=120,
        )

    def git(self, *args, **env):
        return self.run_in_repo("git", *args, **env)

    def setup_hooks(self):
        result = self.run_in_repo("make", "setup")
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def stage(self, name, content):
        (self.repo / name).write_text(content, encoding="utf-8")
        self.assertEqual(self.git("add", name).returncode, 0)

    def commits(self):
        return self.git("rev-list", "--all", "--count").stdout.strip()

    def test_ac_003_01_make_setup(self):
        self.setup_hooks()
        self.setup_hooks()
        self.assertEqual(self.git("config", "core.hooksPath").stdout.strip(), ".githooks")
        for hook in HOOKS:
            self.assertTrue(os.access(self.repo / ".githooks" / hook, os.X_OK), hook)

    def test_ac_003_02_trailers_removed(self):
        message = self.repo / "message"
        message.write_text(MESSAGE, encoding="utf-8")
        result = self.run_in_repo("sh", ".githooks/commit-msg", "message")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(message.read_text(encoding="utf-8"), KEPT)
        self.assertFalse((self.repo / "message.bak").exists())

    def test_ac_003_03_commit_is_clean(self):
        self.setup_hooks()
        self.stage("file.txt", "hello\n")
        result = self.git("commit", "-q", "-m", MESSAGE)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertEqual(self.git("log", "-1", "--format=%B").stdout.strip(), KEPT.strip())

    def test_ac_003_04_secret_rejected(self):
        self.setup_hooks()
        self.stage("leak.txt", f"token = {FAKE_SECRET}\n")
        result = self.git("commit", "-q", "-m", "chore: leak")
        output = result.stdout + result.stderr
        self.assertNotEqual(result.returncode, 0, output)
        self.assertIn("leak.txt", output)
        self.assertNotIn(FAKE_SECRET, output)
        self.assertEqual(self.commits(), "0")

    def test_ac_003_05_clean_commit(self):
        self.setup_hooks()
        self.stage("file.txt", "nothing secret\n")
        result = self.git("commit", "-q", "-m", "chore: clean")
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertEqual(self.commits(), "1")

    def test_ac_003_06_gitleaks_missing(self):
        self.setup_hooks()
        self.stage("file.txt", "hello\n")
        # A PATH holding only what Git and the hooks need: neither gitleaks nor go.
        tools = self.repo.parent / "tools"
        tools.mkdir()
        for tool in ("git", "sh", "sed", "rm"):
            (tools / tool).symlink_to(shutil.which(tool))
        result = self.git("commit", "-q", "-m", "chore: no scanner", PATH=str(tools))
        self.assertNotEqual(result.returncode, 0)
        self.assertIn(INSTALL, result.stdout + result.stderr)
        self.assertEqual(self.commits(), "0")


class ClaudeSettingsTest(unittest.TestCase):
    def test_ac_003_07_claude_settings(self):
        settings = json.loads((ROOT / ".claude" / "settings.json").read_text(encoding="utf-8"))
        self.assertEqual(settings["attribution"], {"commit": "", "pr": ""})


if __name__ == "__main__":
    unittest.main()
