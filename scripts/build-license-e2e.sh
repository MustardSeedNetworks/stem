#!/bin/sh
#
# Build bin/license-e2e/stem, which e2e/license-end.spec.ts runs, and
# bin/license-e2e/key, a license of its last 7 days that only this build
# accepts. The production key cannot sign one for a test.
set -eu

cd "$(dirname "$0")/.."
dir=$PWD/bin/license-e2e
mkdir -p "$dir"
go run ./internal/license/licensetest/e2e
GOFLAGS="-overlay=$dir/overlay.json" ./scripts/build-backend-e2e.sh "$dir/stem"
