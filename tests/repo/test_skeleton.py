"""Verification of spec 002: repository skeleton."""

import os
import re
import subprocess
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
MODULES = ["tasks", "scheduling", "execution", "audit", "identity", "platform"]
LAYERS = ["domain", "app", "ports", "adapters"]
SHARED = ["kernel", "config", "observability", "database", "httpserver"]
TARGETS = ["help", "build", "test"]
ENV_EXAMPLE = {
    "AION_QUEUE_WEIGHTS": "8,4,2,1",
    "AION_WORKER_CONCURRENCY": "10",
    "AION_DEFAULT_MAX_RETRIES": "5",
    "AION_RETRY_BASE": "2s",
    "AION_RETRY_CAP": "10m",
    "AION_DEFAULT_TIMEOUT": "5m",
    "AION_HEARTBEAT_INTERVAL": "10s",
    "AION_HEARTBEAT_MISSES": "3",
    "AION_WORKER_RETENTION": "24h",
    "AION_SHUTDOWN_GRACE": "30s",
    "AION_OUTBOX_POLL": "200ms",
    "AION_OUTBOX_BATCH": "100",
    "AION_CRON_POLL": "1s",
    "AION_IDEMPOTENCY_TTL": "24h",
    "AION_MAX_PAYLOAD": "256KiB",
    "AION_MAX_RESULT": "64KiB",
    "AION_RETENTION_DAYS": "30",
    "AION_RATE_LIMIT_CLIENT": "50:100",
    "AION_LOG_LEVEL": "info",  # added by ADR-0077
    "AION_GATEWAY_CONCURRENCY": "100",  # added by spec 036
}


def read(relative):
    return (ROOT / relative).read_text(encoding="utf-8")


def run(*command, **env):
    # MAKEFLAGS is dropped so that a nested make behaves like one typed by hand.
    clean = {k: v for k, v in os.environ.items() if k not in ("MAKEFLAGS", "MFLAGS", "MAKELEVEL")}
    return subprocess.run(
        command, cwd=ROOT, env={**clean, **env}, capture_output=True, text=True, timeout=600
    )


class SkeletonTest(unittest.TestCase):
    def assert_succeeds(self, result):
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_ac_002_01_make_help(self):
        for command in (["make"], ["make", "help"]):
            result = run(*command)
            self.assert_succeeds(result)
            for target in TARGETS:
                self.assertRegex(result.stdout, rf"(?m)^\s*{target}\s+\S")

    def test_ac_002_02_build(self):
        gomod = read("go.mod")
        self.assertIn("module github.com/Morraban-Grid/aion-grid\n", gomod)
        self.assertRegex(gomod, r"(?m)^go 1\.27\.4$")
        self.assert_succeeds(run("make", "build"))
        self.assert_succeeds(run("make", "build"))
        self.assertTrue((ROOT / "bin" / "aion").is_file())

    @unittest.skipIf(os.environ.get("SKELETON_NESTED") == "1", "nested run")
    def test_ac_002_04_make_test(self):
        result = run("make", "test", SKELETON_NESTED="1")
        self.assert_succeeds(result)
        for expected in ("go test ./...", "tests/docs", "tests/repo"):
            self.assertIn(expected, result.stdout)

    def test_ac_002_05_layout(self):
        files = ["cmd/aion/main.go"]
        for module in MODULES:
            files.append(f"internal/{module}/module.go")
            files += [f"internal/{module}/{layer}/doc.go" for layer in LAYERS]
        files += [f"internal/shared/{name}/doc.go" for name in SHARED]
        for relative in files:
            with self.subTest(file=relative):
                self.assertTrue((ROOT / relative).is_file())

    def test_ac_002_06_env_example(self):
        lines = read(".env.example").splitlines()
        for line in lines:
            self.assertTrue(line == "" or line.startswith("#"), line)
        found = dict(re.findall(r"(?m)^# (AION_\w+)= +# default: (.+)$", "\n".join(lines)))
        self.assertEqual(found, ENV_EXAMPLE)

    def test_ac_002_07_gitignore(self):
        for path in (".env", "bin/aion"):
            self.assertEqual(run("git", "check-ignore", "-q", path).returncode, 0, path)
        self.assertEqual(run("git", "check-ignore", "-q", ".env.example").returncode, 1)

    def test_ac_002_08_license(self):
        text = read("LICENSE")
        self.assertTrue(text.startswith("MIT License\n\nCopyright (c) 2026 Morraban-Grid\n"))
        self.assertIn("Permission is hereby granted, free of charge", text)
        self.assertIn('THE SOFTWARE IS PROVIDED "AS IS"', text)

    def test_ac_002_09_readme(self):
        # The front page and the reference, which holds the requirements and the commands (spec 062).
        front, reference = read("README.md"), read("docs/REFERENCE.md")
        for expected in ("# Aion-Grid", "distributed asynchronous task orchestration", "(docs/SPEC.md)",
                         "(docs/ARCHITECTURE.md)", "(docs/ROADMAP.md)"):
            with self.subTest(text=expected):
                self.assertIn(expected, front)
        for expected in ("Go 1.27.4", "GNU Make", "Python 3", "`make help`", "`make build`", "`make test`"):
            with self.subTest(text=expected):
                self.assertIn(expected, reference)


if __name__ == "__main__":
    unittest.main()
