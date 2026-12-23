#!/usr/bin/env python3
"""The C jobs check out exactly the paths that make them run.

The merge queue skips c-lint, dataplane-safety and c-bench for an entry that
changed none of the `c_jobs` paths. That is safe only while the list holds
everything the jobs read. Each job checks out nothing else, so an unlisted
dependency is a missing file and the job fails. This test keeps the filter and
the three checkouts the same.
"""

from __future__ import annotations

import re
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
CI = (ROOT / ".github" / "workflows" / "ci.yml").read_text(encoding="utf-8")
JOBS = ("c-lint", "dataplane-safety", "c-bench")


def filter_paths() -> list[str]:
    block = re.search(r"^        c_jobs:\n((?:          - '.*'\n)+)", CI, re.M)
    if block is None:
        raise AssertionError("ci.yml declares no c_jobs filter")
    return re.findall(r"- '(.*)'", block[1])


def job(name: str) -> str:
    return re.split(r"^  [a-z][a-z0-9-]*:\n", CI.split(f"\n  {name}:\n", 1)[1], maxsplit=1, flags=re.M)[0]


class CJobPaths(unittest.TestCase):
    def test_each_job_checks_out_exactly_the_filter(self) -> None:
        want = ["/" + path.removesuffix("**") for path in filter_paths()]
        for name in JOBS:
            with self.subTest(job=name):
                body = job(name)
                self.assertEqual(body.count("actions/checkout@"), 1)
                self.assertIn("sparse-checkout-cone-mode: false\n", body)
                block = re.search(r"          sparse-checkout: \|\n((?:            /.*\n)+)", body)
                self.assertIsNotNone(block)
                self.assertEqual([line.strip() for line in block[1].splitlines()], want)

    def test_each_job_runs_on_the_filter_alone(self) -> None:
        for name in JOBS:
            with self.subTest(job=name):
                self.assertIn("    if: fromJSON(needs.changes.outputs.filters).c_jobs == 'true'\n", job(name))

    def test_every_listed_path_exists(self) -> None:
        for path in filter_paths():
            with self.subTest(path=path):
                self.assertTrue((ROOT / path.removesuffix("/**")).exists())


if __name__ == "__main__":
    unittest.main()
