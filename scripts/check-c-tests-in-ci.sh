#!/usr/bin/env bash
# check-c-tests-in-ci.sh - fail when a C test in tests/c is run by no workflow (#2727).
# It asks make what the C targets that the workflows call would run.
set -euo pipefail
cd "$(dirname "$0")/.."

targets="$(sed 's/^[[:space:]]*#.*//' .github/workflows/*.yml | grep -oE 'make c-[a-z-]+' |
	sed 's/^make //' | sort -u)" || true
runs=""
for target in ${targets}; do
	runs+="$(make -n UNAME=Linux CC=clang "${target}" | grep -oE '^[^#]*(run-c-tests\.sh|\./bin/).*')"$'\n' || true
done

status=0
for file in tests/c/test_*.c; do
	name="$(basename "${file}" .c)"
	grep -qE '^int main\(' "${file}" || continue # a helper, not a test
	if ! grep -qwE "${name}(_asan)?" <<< "${runs}"; then
		echo "FAIL: no workflow runs ${file}"
		status=1
	fi
done
[ "${status}" -ne 0 ] || echo "Every C test is run by a workflow."
exit "${status}"
