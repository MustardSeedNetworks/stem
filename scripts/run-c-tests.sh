#!/usr/bin/env bash
# run-c-tests.sh NAME... - run each C test from bin/ and say how long it took. It
# runs them all, so that one failure does not hide the next, and fails at the end.
set -uo pipefail

[ $# -gt 0 ] || { echo "run-c-tests: no test named" >&2; exit 1; }
output="$(mktemp)"
trap 'rm -f "${output}"' EXIT
failed=()
for name in "$@"; do
	started=${SECONDS}
	if "./bin/${name}" > "${output}" 2>&1; then
		printf 'ok    %4d s  %s\n' $((SECONDS - started)) "${name}"
	else
		status=$?
		printf 'FAIL  %4d s  %s (exit %d)\n' $((SECONDS - started)) "${name}" "${status}"
		cat "${output}"
		failed+=("${name}")
	fi
done
if [ ${#failed[@]} -gt 0 ]; then
	printf '%d of %d C tests failed: %s\n' ${#failed[@]} $# "${failed[*]}"
	exit 1
fi
printf 'All %d C tests passed in %d s.\n' $# "${SECONDS}"
