"""Verification of spec 005: static checks of the local dependencies (no Docker needed)."""

import json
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
        # The images of Aion are built here (ADR-0143) and checked by AC-063-07.
        images = [
            image
            for image in re.findall(r"(?m)^\s+image:\s*(\S+)$", text)
            if not image.startswith("aion-grid/")
        ]
        # Both Hydra services share one image line. Prometheus and Grafana are those of spec 051.
        self.assertEqual(
            sorted(image.split(":")[0] for image in images),
            [
                "axllent/mailpit",
                "chrislusf/seaweedfs",
                "grafana/grafana",
                "oryd/hydra",
                "postgres",
                "prom/prometheus",
                "redis",
            ],
        )
        for image in images:
            self.assertRegex(image, r":v?\d+\.\d+(\.\d+)?(-alpine)?$")
        # A configurable port counts with its default value (ADR-0076).
        resolved = re.sub(r"\$\{AION_\w+_PORT:-(\d+)\}", r"\1", text)
        ports = re.findall(r'(?m)^\s+- "([\d.]*:?\d+:\d+)"$', resolved)
        self.assertEqual(
            # 5173 is the dashboard of `make up` and 3000 is Grafana.
            sorted(int(port.split(":")[-2]) for port in ports if ":5173:" not in port and ":3000:" not in port),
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


class WholeSystemTest(unittest.TestCase):
    def test_ac_063_07_local_ports_and_no_secrets(self):
        text = COMPOSE.read_text(encoding="utf-8")
        self.assertIn('- "127.0.0.1:5173:8080"', text)
        for name in ("AION_GATEWAY_TOKEN", "AION_DEV_S3_SECRET_KEY"):
            self.assertIn(f"${{{name}:?", text)
        # The password goes on the standard input, not into the Compose file.
        self.assertNotIn("AION_ADMIN_PASSWORD", text)

    def test_ac_063_03_the_python_worker_comes_back(self):
        text = COMPOSE.read_text(encoding="utf-8")
        service = re.search(r"(?ms)^  python-worker:\n(.*?)^  web:", text).group(1)
        self.assertIn("restart: unless-stopped", service)
        self.assertIn("restart: true", service)

    def test_ac_051_07_one_dashboard_from_files(self):
        folder = ROOT / "deploy" / "observability"
        board = json.loads((folder / "grafana/dashboards/aion-grid.json").read_text("utf-8"))
        self.assertEqual(board["title"], "Aion-Grid")
        self.assertFalse(board["editable"])
        scraped = (folder / "prometheus.yml").read_text(encoding="utf-8")
        for target in ("api:8080", "scheduler:8081", "worker:8082", "gateway:8083"):
            self.assertIn(target, scraped)
        text = COMPOSE.read_text(encoding="utf-8")
        self.assertIn('- "127.0.0.1:${AION_GRAFANA_PORT:-3000}:3000"', text)
        self.assertIn("GF_AUTH_ANONYMOUS_ORG_ROLE: Viewer", text)
        self.assertNotIn("9090:", text)

    def test_ac_063_02_password_of_the_administrator(self):
        with tempfile.TemporaryDirectory() as directory:
            env = Path(directory) / ".env"
            subprocess.run(["sh", str(GENERATOR), str(env)], check=True)
            found = re.search(r"(?m)^AION_ADMIN_PASSWORD=([0-9a-f]{32})$", env.read_text("utf-8"))
            self.assertIsNotNone(found)
            self.assertEqual(stat.S_IMODE(env.stat().st_mode), 0o600)

    def test_ac_063_08_dev_deps_leaves_the_services_of_aion_out(self):
        makefile = (ROOT / "Makefile").read_text(encoding="utf-8")
        started = re.search(r"(?m)^dev-deps:.*\n\t(.*)$", makefile).group(1)
        self.assertNotIn("--profile", started)
        down = re.search(r"(?m)^down:.*\n\t(.*)$", makefile).group(1)
        self.assertNotIn("--volumes", down)


if __name__ == "__main__":
    unittest.main()
