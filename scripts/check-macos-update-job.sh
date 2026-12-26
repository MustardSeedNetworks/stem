#!/usr/bin/env bash
#
# The macOS package's scripts must not unload the update job. An update from
# Settings, or an automatic one, runs as the launchd job com.stem.update, and
# that job is running the installer: unloading it kills the updater before it
# can check the new version or put the old one back.
#
# So every launchctl command that ends a job has to name the daemon, as com.stem or
# as "com.$PRODUCT". Any other variable or a loop is refused too, because this check
# could not tell what it stops.

set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

files=(deploy/macos/scripts/* deploy/macos/build-pkg.sh deploy/launchd/launchd-jobs.sh)
ends='launchctl[[:space:]]+(bootout|unload|remove|kill|disable|kickstart[[:space:]]+-k)'
daemon='launchctl[[:space:]]+(bootout|disable)[[:space:]]+(system/com\.stem([[:space:]]|$)|"system/com\.\$PRODUCT")'

if grep -nE "$ends" "${files[@]}" | grep -vE ':[0-9]+:[[:space:]]*#' | grep -vE "$daemon"; then
	echo "error: a package script may end the update job that is running it (see scripts/check-macos-update-job.sh)" >&2
	exit 1
fi
if ! grep -qx "[[:space:]]*stop_service" deploy/macos/scripts/preinstall ||
	! grep -qx "PRODUCT=stem" deploy/macos/scripts/preinstall ||
	! grep -qE "$daemon" deploy/launchd/launchd-jobs.sh; then
	echo "error: preinstall no longer stops the daemon as this check knows it, so the check proves nothing" >&2
	exit 1
fi
echo "macOS package scripts leave the update job alone"
