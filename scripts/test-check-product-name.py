#!/usr/bin/env python3
"""Self-tests for the product-name check."""

from __future__ import annotations

import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

CHECKER = Path(__file__).with_name("check-product-name.py")


class ProductNameTest(unittest.TestCase):
    def check(self, path: str, content: str) -> subprocess.CompletedProcess[str]:
        with tempfile.TemporaryDirectory() as root:
            target = Path(root) / path
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_text(content, encoding="utf-8")
            subprocess.run(["git", "-C", root, "init", "-q"], check=True)
            subprocess.run(["git", "-C", root, "add", "."], check=True)
            return subprocess.run(
                [sys.executable, CHECKER, "--root", root], capture_output=True, text=True, check=False
            )

    def test_refuses_the_old_name_and_says_where(self) -> None:
        for path, text in (
            ("cmd/stem/main.go", 'x := "The Stem"\n'),
            ("README.md", "# The Stem\n"),
            (".goreleaser.yml", "description: The Stem\n"),
            ("tests/smoke/banner.sh", 'echo "THE STEM"\n'),
            ("deploy/macos/uninstall.sh", 'echo "The Stem left \\"The Stem Self-Signed\\""\n'),
        ):
            with self.subTest(path):
                result = self.check(path, text)
                self.assertEqual(1, result.returncode, result.stdout + result.stderr)
                self.assertIn(f"{path}:1", result.stdout)

    def test_accepts_the_name_prose_identifiers_and_history(self) -> None:
        for path, text in (
            ("cmd/stem/main.go", 'x := "Stem"\n'),
            ("cmd/stem/cmd_open.go", "// Finds the Stem running on this computer.\n"),
            ("internal/api/server_tls.go", '"The Stem Self-Signed"\n'),
            ("internal/report/signer.go", '"The Stem report signing key"\n'),
            ("docs/README.md", "`03-The-Stem/THE_STEM_API_REFERENCE.md`\n"),
            ("CHANGELOG.md", "The Stem 0.1.0\n"),
            ("LICENSE", "Licensed Work: The Stem\n"),
        ):
            with self.subTest(path):
                result = self.check(path, text)
                self.assertEqual(0, result.returncode, result.stdout + result.stderr)


if __name__ == "__main__":
    unittest.main()
