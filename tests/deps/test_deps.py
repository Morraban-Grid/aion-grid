"""Verification of spec 005: checks against the running local dependencies (make test-deps)."""

import base64
import json
import os
import smtplib
import subprocess
import unittest
import urllib.parse
import urllib.request
import uuid
from email.message import EmailMessage
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
COMPOSE = ["docker", "compose", "--env-file", ".env", "-f", "deploy/compose/docker-compose.yml"]
SERVICES = ["postgres", "redis", "hydra", "seaweedfs", "mailpit"]


def run(*command, **kwargs):
    env = {k: v for k, v in os.environ.items() if not k.startswith(("MAKE", "MFLAGS"))}
    result = subprocess.run(
        command, cwd=ROOT, env=env, capture_output=True, text=True, timeout=900, **kwargs
    )
    if result.returncode != 0:
        raise AssertionError(f"{command[0:3]} failed: {result.stdout}{result.stderr}")
    return result.stdout.strip()


def sql(statement, database="aion"):
    return run(*COMPOSE, "exec", "-T", "postgres", "psql", "-U", "aion", "-d", database,
               "-v", "ON_ERROR_STOP=1", "-tAqc", statement)


def http(method, url, data=None, headers=None):
    request = urllib.request.Request(url, data=data, method=method, headers=headers or {})
    with urllib.request.urlopen(request, timeout=30) as response:
        body = response.read()
    # Some endpoints answer with plain text, for example Mailpit's DELETE.
    return json.loads(body) if body.lstrip().startswith((b"{", b"[")) else None


def setting(name):
    for line in (ROOT / ".env").read_text(encoding="utf-8").splitlines():
        if line.startswith(f"{name}="):
            value = line.split("=", 1)[1]
    return value


class DependenciesTest(unittest.TestCase):
    def test_ac_005_01_up_is_healthy(self):
        run("make", "dev-deps")
        run("make", "dev-deps")
        for service in SERVICES:
            container = run(*COMPOSE, "ps", "-q", service)
            health = run("docker", "inspect", "-f", "{{.State.Health.Status}}", container)
            self.assertEqual(health, "healthy", service)

    def test_ac_005_02_postgres(self):
        self.assertTrue(sql("SHOW server_version").startswith("18."))
        names = sql("SELECT datname FROM pg_database").split()
        self.assertIn("aion", names)
        self.assertIn("hydra", names)

    def test_ac_005_03_redis(self):
        cli = [*COMPOSE, "exec", "-T", "redis", "redis-cli"]
        self.assertEqual(run(*cli, "ping"), "PONG")
        self.assertRegex(run(*cli, "info", "server"), r"redis_version:8\.")

    def test_ac_041_01_dashboard_client(self):
        _, body = http("GET", "http://127.0.0.1:4445/admin/clients/aion-dashboard")
        client = json.loads(body)
        self.assertEqual(client["token_endpoint_auth_method"], "none")
        self.assertEqual(client["redirect_uris"], ["http://localhost:5173/auth/callback"])
        self.assertEqual(client["authorization_code_grant_access_token_lifespan"], "15m0s")

    def test_ac_005_04_hydra_jwt(self):
        for port in (4444, 4445):
            http("GET", f"http://127.0.0.1:{port}/health/ready")
        client = http(
            "POST", "http://127.0.0.1:4445/admin/clients",
            json.dumps({
                "client_name": "aion-test", "grant_types": ["client_credentials"],
                "scope": "tasks:read", "token_endpoint_auth_method": "client_secret_basic",
            }).encode(),
            {"Content-Type": "application/json"},
        )
        self.addCleanup(http, "DELETE", f"http://127.0.0.1:4445/admin/clients/{client['client_id']}")
        credentials = f"{client['client_id']}:{client['client_secret']}".encode()
        token = http(
            "POST", "http://127.0.0.1:4444/oauth2/token",
            urllib.parse.urlencode({"grant_type": "client_credentials", "scope": "tasks:read"}).encode(),
            {"Authorization": "Basic " + base64.b64encode(credentials).decode()},
        )["access_token"]
        parts = token.split(".")
        self.assertEqual(len(parts), 3, "access token is not a JWT")
        claims = json.loads(base64.urlsafe_b64decode(parts[1] + "=" * (-len(parts[1]) % 4)))
        self.assertEqual(claims["iss"], "http://localhost:4444")

    def test_ac_005_05_s3(self):
        url = f"http://127.0.0.1:8333/aion-files/test-{uuid.uuid4()}"
        # The credentials go through standard input so that they are not in the process list.
        config = f'user = "{setting("AION_DEV_S3_ACCESS_KEY")}:{setting("AION_DEV_S3_SECRET_KEY")}"\n'
        curl = ["curl", "-fsS", "--config", "-", "--aws-sigv4", "aws:amz:us-east-1:s3"]
        run(*curl, "-X", "PUT", "--data-binary", "hello aion", url, input=config)
        try:
            self.assertEqual(run(*curl, url, input=config), "hello aion")
        finally:
            run(*curl, "-X", "DELETE", url, input=config)

    def test_ac_005_06_mail(self):
        subject = f"aion-test-{uuid.uuid4()}"
        message = EmailMessage()
        message["From"], message["To"] = "test@aion.local", "owner@aion.local"
        message["Subject"] = subject
        message.set_content("hello")
        with smtplib.SMTP("127.0.0.1", 1025, timeout=30) as smtp:
            smtp.send_message(message)
        found = http("GET", f"http://127.0.0.1:8025/api/v1/search?query={subject}")["messages"]
        self.assertEqual([m["Subject"] for m in found], [subject])
        http("DELETE", "http://127.0.0.1:8025/api/v1/messages",
             json.dumps({"IDs": [found[0]["ID"]]}).encode(), {"Content-Type": "application/json"})

    def test_ac_005_07_data_persists(self):
        table = f"aion_test_{uuid.uuid4().hex}"
        sql(f"CREATE TABLE {table} (v int); INSERT INTO {table} VALUES (42)")
        try:
            run("make", "dev-deps-down")
            run("make", "dev-deps")
            self.assertEqual(sql(f"SELECT v FROM {table}"), "42")
        finally:
            sql(f"DROP TABLE IF EXISTS {table}")


if __name__ == "__main__":
    unittest.main()
