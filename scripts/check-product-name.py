#!/usr/bin/env python3
"""The product is Stem, not "The Stem" (owner decision 2026-09-15, all products).

The match is case-sensitive, so ordinary prose about "the Stem on this
computer" passes. A sentence that starts with "The Stem" does not: reword it,
because that is where the old name creeps back in.
"""

from __future__ import annotations

import argparse
import re
import subprocess
import sys
from pathlib import Path

# Text that must not be rewritten: history, the licensed work's legal name, and
# this check.
SKIP = (
    "CHANGELOG.md",
    "LICENSE",
    "docs/audits/",
    "scripts/check-product-name.py",
    "scripts/test-check-product-name.py",
)

# The two certificate names keep it: trust stores and signed reports are matched
# by them.
PATTERN = re.compile(r"The Stem(?! Self-Signed| report signing key)|THE STEM(?![_A-Z])")


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--root", type=Path, default=Path(__file__).resolve().parent.parent)
    root = parser.parse_args().root

    listed = subprocess.run(["git", "-C", root, "ls-files", "-z"], capture_output=True, text=True, check=True)
    findings = []
    for name in listed.stdout.split("\0"):
        if not name or name.startswith(SKIP):
            continue
        try:
            text = (root / name).read_text(encoding="utf-8")
        except (UnicodeDecodeError, FileNotFoundError, IsADirectoryError):
            continue  # binary, deleted, or a submodule
        findings += [
            f"  {name}:{number}: {line.strip()[:100]}"
            for number, line in enumerate(text.splitlines(), 1)
            if PATTERN.search(line)
        ]

    if findings:
        print('FAIL: the product is "Stem", without "The":', *findings, sep="\n")
        return 1
    print('OK: no "The Stem".')
    return 0


if __name__ == "__main__":
    sys.exit(main())
