"""Verification of spec 042: the image of the dashboard (AC-042-08, AC-042-09). Needs Docker."""

import re
import subprocess
import time
import unittest
import urllib.error
import urllib.request
import uuid
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
IMAGE = "aion-grid/web:dev"
NGINX = (
    "nginxinc/nginx-unprivileged:1.30.6-alpine"
    "@sha256:f5116ed4606f3eb015dd4a8e28cb9b351476dc0ad4bc6e9f93b19cec130cdf03"
)


def docker(*args, check=True):
    result = subprocess.run(["docker", *args], cwd=ROOT, capture_output=True, text=True, timeout=900)
    if check and result.returncode != 0:
        raise AssertionError(result.stdout + result.stderr)
    return result


class WebImageTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        docker("build", "-q", "-f", "deploy/docker/web.Dockerfile", "-t", IMAGE, ".")
        name = f"aion-web-test-{uuid.uuid4().hex[:8]}"
        cls.addClassCleanup(docker, "network", "rm", name, check=False)
        docker("network", "create", name)
        # Stand-ins for the API and Hydra: each one says who it is and what it was asked.
        for service in ("api", "hydra"):
            container = f"{name}-{service}"
            cls.addClassCleanup(docker, "rm", "-f", container, check=False)
            docker(
                "create", "--name", container, "--network", name, "--network-alias", service,
                "--entrypoint", "sh", NGINX, "-c",
                "printf 'server { listen 8080; location / { return 200 \"%s $request_method $request_uri\"; } }' "
                f"{service} > /etc/nginx/conf.d/default.conf && exec nginx -g 'daemon off;'",
            )
            docker("start", container)
        cls.web = f"{name}-web"
        cls.addClassCleanup(docker, "rm", "-f", cls.web, check=False)
        docker(
            "run", "-d", "--name", cls.web, "--network", name, "-p", "127.0.0.1::8080",
            "-e", "AION_WEB_API_URL=http://api:8080", "-e", "AION_WEB_HYDRA_URL=http://hydra:8080", IMAGE,
        )
        cls.base = "http://" + docker("port", cls.web, "8080/tcp").stdout.split()[0]
        deadline = time.monotonic() + 30
        while True:
            try:
                cls.get("/healthz")
                return
            except OSError:
                if time.monotonic() > deadline:
                    raise AssertionError(docker("logs", cls.web).stderr) from None
                time.sleep(0.2)

    @classmethod
    def get(cls, path):
        try:
            with urllib.request.urlopen(cls.base + path, timeout=10) as response:
                return response.status, response.headers, response.read().decode()
        except urllib.error.HTTPError as error:
            return error.code, error.headers, error.read().decode()

    def test_ac_042_08_serves_the_application_without_root(self):
        for path in ("/", "/tasks", "/oauth-clients", "/auth/login?login_challenge=x"):
            status, _, body = self.get(path)
            self.assertEqual(status, 200, path)
            self.assertIn('<div id="root">', body, path)
        self.assertEqual(self.get("/healthz")[2], "ok\n")
        self.assertNotEqual(docker("exec", self.web, "id", "-u").stdout.strip(), "0")
        self.assertEqual(self.get("/assets/missing.js")[0], 404)

    def test_ac_042_08_forwards_to_the_services(self):
        for path, service in (
            ("/api/v1/tasks?limit=1", "api"),
            ("/api/v1/events", "api"),
            ("/oauth2/auth?client_id=x", "hydra"),
            ("/.well-known/openid-configuration", "hydra"),
            ("/userinfo", "hydra"),
        ):
            self.assertEqual(self.get(path)[2], f"{service} GET {path}", path)

    def test_ac_042_08_needs_both_addresses(self):
        result = docker("run", "--rm", "-e", "AION_WEB_API_URL=http://127.0.0.1:1", IMAGE, check=False)
        self.assertNotEqual(result.returncode, 0)

    def test_ac_042_09_ac_043_10_headers_and_caching(self):
        _, headers, page = self.get("/")
        policy = headers["Content-Security-Policy"]
        for part in ("default-src 'self'", "frame-ancestors 'self'", "base-uri 'none'"):
            self.assertIn(part, policy)
        self.assertNotIn("unsafe", policy)
        self.assertEqual(headers["X-Content-Type-Options"], "nosniff")
        self.assertEqual(headers["Referrer-Policy"], "no-referrer")
        self.assertEqual(headers["Cache-Control"], "no-cache")
        self.assertNotRegex(page, r"<script(?![^>]*\ssrc=)", "no inline script")
        self.assertNotRegex(page, r"""(src|href)=["']https?:""", "nothing from another host")
        script = re.search(r'src="(/assets/[^"]+\.js)"', page).group(1)
        _, headers, _ = self.get(script)
        self.assertEqual(headers["Cache-Control"], "public, max-age=31536000, immutable")
        self.assertIn("default-src", headers["Content-Security-Policy"])
        self.assertIsNone(self.get("/api/v1/tasks")[1]["Cache-Control"])

    def test_ac_042_09_the_log_has_no_query(self):
        self.get("/oauth2/auth?login_verifier=very-secret")
        logs = docker("logs", self.web)
        self.assertIn('"GET /oauth2/auth"', logs.stdout)
        self.assertNotIn("very-secret", logs.stdout + logs.stderr)


if __name__ == "__main__":
    unittest.main()
