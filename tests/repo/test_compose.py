"""Verification of spec 005: static checks of the local dependencies (no Docker needed)."""

import re
import stat
import subprocess
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
COMPOSE = ROOT / "deploy" / "compose" / "docker-compose.yml"
GENERATOR = ROOT / "deploy" / "compose" / "generate-env.sh"
SECRETS = [
    "AION_DEV_POSTGRES_PASSWORD",
    "AION_DEV_HYDRA_SYSTEM_SECRET",
    "AION_DEV_S3_ACCESS_KEY",
    "AION_DEV_S3_SECRET_KEY",
]


def values(path):
    return dict(re.findall(r"(?m)^(AION_DEV_\w+)=(.*)$", path.read_text(encoding="utf-8")))


class ComposeTest(unittest.TestCase):
    def test_ac_005_08_pinned_and_local(self):
        text = COMPOSE.read_text(encoding="utf-8")
        images = re.findall(r"(?m)^\s+image:\s*(\S+)$", text)
        # Both Hydra services share one image line, so there are five.
        self.assertEqual(
            sorted(image.split(":")[0] for image in images),
            ["axllent/mailpit", "chrislusf/seaweedfs", "oryd/hydra", "postgres", "redis"],
        )
        for image in images:
            self.assertRegex(image, r":v?\d+\.\d+(\.\d+)?(-alpine)?$")
        # A configurable port counts with its default value (ADR-0076).
        resolved = re.sub(r"\$\{AION_DEV_\w+_PORT:-(\d+)\}", r"\1", text)
        ports = re.findall(r'(?m)^\s+- "([\d.]*:?\d+:\d+)"$', resolved)
        self.assertEqual(
            sorted(int(port.split(":")[-2]) for port in ports),
            [1025, 4444, 4445, 5432, 6379, 8025, 8333],
        )
        for port in ports:
            self.assertTrue(port.startswith("127.0.0.1:"), port)
        self.assertNotIn("network_mode", text)

    def test_ac_005_09_no_secrets(self):
        text = COMPOSE.read_text(encoding="utf-8")
        for name in SECRETS:
            self.assertIn(f"${{{name}:?", text)
        hydra = (ROOT / "deploy" / "hydra" / "hydra.yml").read_text(encoding="utf-8")
        self.assertNotRegex(hydra, r"(?m)^\s*(secrets|dsn|system):")
        example = (ROOT / ".env.example").read_text(encoding="utf-8")
        for name in SECRETS:
            self.assertRegex(example, rf"(?m)^# {name}=$")

        with tempfile.TemporaryDirectory() as directory:
            env = Path(directory) / ".env"
            env.write_text("AION_DEV_S3_ACCESS_KEY=kept", encoding="utf-8")  # no final newline
            subprocess.run(["sh", str(GENERATOR), str(env)], check=True)
            first = values(env)
            subprocess.run(["sh", str(GENERATOR), str(env)], check=True)
            self.assertEqual(values(env), first)
            self.assertEqual(sorted(first), sorted(SECRETS))
            self.assertEqual(first["AION_DEV_S3_ACCESS_KEY"], "kept")
            for name in SECRETS:
                if name != "AION_DEV_S3_ACCESS_KEY":
                    self.assertRegex(first[name], r"^[0-9a-f]{20,}$")
            self.assertEqual(stat.S_IMODE(env.stat().st_mode), 0o600)


if __name__ == "__main__":
    unittest.main()
