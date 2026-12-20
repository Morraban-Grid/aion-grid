"""Verification of spec 063 against the running system (`make up`). Standard library only."""

import base64
import hashlib
import http.cookiejar
import json
import re
import secrets
import subprocess
import time
import unittest
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
BASE = "http://localhost:5173"
COMPOSE = ["docker", "compose", "--env-file", ".env", "-f", "deploy/compose/docker-compose.yml"]


def settings():
    text = (ROOT / ".env").read_text(encoding="utf-8")
    return dict(re.findall(r"(?m)^(AION_\w+)=(.+)$", text))


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args):
        return None


class Browser:
    """Follows the login as a browser does, one redirect at a time."""

    def __init__(self):
        cookies = urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar())
        self.opener = urllib.request.build_opener(cookies, NoRedirect)

    def call(self, url, body=None, form=None, token=None):
        headers, data = {}, None
        if body is not None:
            headers["Content-Type"], data = "application/json", json.dumps(body).encode()
        if form is not None:
            data = urllib.parse.urlencode(form).encode()
        if token:
            headers["Authorization"] = f"Bearer {token}"
        request = urllib.request.Request(urllib.parse.urljoin(BASE, url), data, headers)
        try:
            with self.opener.open(request, timeout=30) as response:
                return response.status, response.headers, response.read()
        except urllib.error.HTTPError as error:
            return error.code, error.headers, error.read()

    def redirect(self, url):
        status, headers, body = self.call(url)
        assert status in (302, 303), f"{url}: {status} {body[:300]}"
        return headers["Location"]

    def answer(self, route, body):
        status, _, text = self.call(f"/api/v1/auth/{route}", body=body)
        assert status == 200, f"{route}: {status} {text[:300]}"
        return json.loads(text)["redirect_to"]


def parameter(url, name):
    return urllib.parse.parse_qs(urllib.parse.urlparse(url).query)[name][0]


def log_in(password):
    browser = Browser()
    verifier = secrets.token_urlsafe(32)
    digest = hashlib.sha256(verifier.encode()).digest()
    query = urllib.parse.urlencode(
        {
            "client_id": "aion-dashboard",
            "response_type": "code",
            "redirect_uri": f"{BASE}/auth/callback",
            "scope": "openid tasks:read tasks:write workers:read",
            "audience": "aion-api",
            "state": secrets.token_urlsafe(16),
            "code_challenge": base64.urlsafe_b64encode(digest).decode().rstrip("="),
            "code_challenge_method": "S256",
        }
    )
    page = browser.redirect(f"/oauth2/auth?{query}")
    back = browser.answer(
        "login",
        {
            "login_challenge": parameter(page, "login_challenge"),
            "email": "admin@aion.localhost",
            "password": password,
        },
    )
    page = browser.redirect(back)
    back = browser.answer(
        "consent", {"consent_challenge": parameter(page, "consent_challenge"), "accept": True}
    )
    callback = browser.redirect(back)
    status, _, text = browser.call(
        "/oauth2/token",
        form={
            "grant_type": "authorization_code",
            "client_id": "aion-dashboard",
            "redirect_uri": f"{BASE}/auth/callback",
            "code": parameter(callback, "code"),
            "code_verifier": verifier,
        },
    )
    assert status == 200, f"token: {status} {text[:300]}"
    return browser, json.loads(text)["access_token"]


BOARD = ROOT / "deploy" / "observability" / "grafana" / "dashboards" / "aion-grid.json"


def grafana(path, body=None):
    """Asks Grafana without signing in."""
    data = None if body is None else json.dumps(body).encode()
    port = settings().get("AION_GRAFANA_PORT", "3000")
    request = urllib.request.Request(f"http://localhost:{port}{path}", data, {"Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(request, timeout=30) as response:
            return response.status, json.loads(response.read())
    except urllib.error.HTTPError as error:
        return error.code, None


def series(expression):
    query = urllib.parse.urlencode({"query": expression})
    status, answer = grafana(f"/api/datasources/proxy/uid/prometheus/api/v1/query?{query}")
    assert status == 200, f"{expression}: {status}"
    return answer["data"]["result"]


def until(check, seconds=60):
    end = time.monotonic() + seconds
    while True:
        value = check()
        if value or time.monotonic() > end:
            return value
        time.sleep(1)


class StackTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.settings = settings()
        cls.browser, cls.token = log_in(cls.settings["AION_ADMIN_PASSWORD"])

    def read(self, url, body=None):
        status, _, text = self.browser.call(url, body=body, token=self.token)
        self.assertIn(status, (200, 202), text[:300])
        return json.loads(text)

    def test_ac_063_01_the_dashboard_answers(self):
        status, _, text = Browser().call("/tasks")
        self.assertEqual(status, 200)
        self.assertIn(b"<title>", text)

    def test_ac_063_05_a_task_succeeds(self):
        body = {"type": "chaos.run", "payload": {}}
        task = self.read("/api/v1/tasks", body=body)
        status = until(
            lambda: self.read(f"/api/v1/tasks/{task['id']}")["status"] == "succeeded"
        )
        self.assertTrue(status, self.read(f"/api/v1/tasks/{task['id']}"))

    def test_ac_063_06_both_workers_are_active(self):
        def runtimes():
            items = self.read("/api/v1/workers")["items"]
            active = {w["runtime"] for w in items if w["status"] == "active"}
            return active >= {"go", "python"}

        self.assertTrue(until(runtimes), self.read("/api/v1/workers"))

    def test_ac_063_07_the_secrets_are_not_in_the_logs(self):
        logs = subprocess.run(
            [*COMPOSE, "--profile", "app", "logs", "--no-color"],
            cwd=ROOT,
            check=True,
            capture_output=True,
            text=True,
        ).stdout
        for name, value in self.settings.items():
            # The access key of the file storage is a name, not a secret: SeaweedFS logs it.
            if re.search("PASSWORD|SECRET|TOKEN", name):
                self.assertFalse(value in logs, f"{name} is in the logs")

    def test_ac_051_01_the_dashboard_address_does_not_forward_the_metrics(self):
        _, _, text = Browser().call("/metrics")
        self.assertNotIn(b"go_goroutines", text)

    def test_ac_051_07_grafana_shows_the_dashboard_to_read(self):
        status, found = grafana("/api/search?type=dash-db")
        self.assertEqual(status, 200)
        self.assertEqual([board["title"] for board in found], ["Aion-Grid"])
        status, _ = grafana("/api/dashboards/db", {"dashboard": {"title": "Mine"}})
        self.assertIn(status, (401, 403))
        up = until(lambda: len(series("up == 1")) == 4)
        self.assertTrue(up, series("up"))

    def test_ac_051_08_every_panel_has_data(self):
        self.read("/api/v1/tasks", body={"type": "chaos.run", "payload": {}})
        panels = json.loads(BOARD.read_text(encoding="utf-8"))["panels"]
        for panel in panels:
            for target in panel["targets"]:
                with self.subTest(panel=panel["title"]):
                    self.assertTrue(until(lambda: series(target["expr"])), target["expr"])


if __name__ == "__main__":
    unittest.main()
