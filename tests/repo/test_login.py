"""Verification of spec 041: the documents of login, consent and logout."""

import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]


def read(relative):
    return (ROOT / relative).read_text(encoding="utf-8")


class LoginDocumentsTest(unittest.TestCase):
    def test_ac_041_15_the_documents_describe_the_login(self):
        expected = {
            "docs/REFERENCE.md": ("/api/v1/auth", "aion-dashboard", "8 hours", "15 minutes", "AION_TRUSTED_PROXIES"),
            "docs/ARCHITECTURE.md": ("spec 041, ADR-0138", "aion admin dashboard-client"),
            "docs/SPEC.md": ("`/auth/logout`", "`/auth/me`", "`AION_RATE_LIMIT_USER`"),
            ".env.example": ("AION_HYDRA_ADMIN_URL", "AION_DASHBOARD_URL", "AION_TRUSTED_PROXIES",
                             "AION_RATE_LIMIT_USER"),
            "api/openapi.yaml": ("  /auth/login:", "  /auth/consent:", "  /auth/logout:", "  /auth/me:"),
            "deploy/hydra/hydra.yml": ("logout: ", "allowed_top_level_claims"),
        }
        for document, texts in expected.items():
            content = read(document)
            for text in texts:
                self.assertIn(text, content, f"{document}: {text}")


if __name__ == "__main__":
    unittest.main()
