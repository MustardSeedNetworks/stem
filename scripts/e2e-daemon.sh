#!/bin/sh
#
# Run the stem daemon the E2E suite and the phone-width gate test against, from
# RUN_DIR, listening on PORT. Stays in the foreground (it execs stem), so a
# caller backgrounds it and owns its lifetime.
#
#   scripts/e2e-daemon.sh RUN_DIR PORT [unclaimed]
#
# The daemon is claimed first with `stem setup --updates off --password-stdin`,
# as a headless install is (off, so a run never asks GitHub for releases),
# with a password generated for the run and written to RUN_DIR/admin-password
# (owner-only); the suite reads it as E2E_ADMIN_PASSWORD. With "unclaimed" it is left for
# e2e/first-run-setup.spec.ts to claim through the setup wizard.
#
# scripts/run-e2e.sh starts it on a free port and reaps it. The phone-width job
# in ci.yml starts it on a fixed one, since the gate's base-url is a workflow
# input.
set -eu

if [ "$#" -lt 2 ] || [ "$#" -gt 3 ] || { [ "$#" -eq 3 ] && [ "$3" != unclaimed ]; }; then
  printf 'usage: %s RUN_DIR PORT [unclaimed]\n' "$0" >&2
  exit 2
fi
run_dir=$1
port=$2
claim=${3:-claimed}
repo_dir=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)

mkdir -p "$run_dir"
cd "$run_dir"
# e2e/license-end.spec.ts runs a build that accepts its license.
stem=${E2E_STEM:-$repo_dir/bin/stem}
# global-setup logs in once with TEST_CREDENTIALS. The rate limit is raised,
# not disabled — the whole suite drives one daemon from one IP across two
# browsers, and the compiled-in
# API (100/min) and authentication (5/min) defaults run dry mid-run. Neither
# override can go below its default, so both limiters remain exercised.
#
# STEM_DATA_DIR is the run directory so activation state (.license) lives in it
# rather than the packaged data directory. Without this a local run reads, and
# a started trial writes, the machine's real license file, so the license specs
# would see a different daemon locally than in CI, where it is always empty.
export STEM_DATA_DIR="$PWD"
if [ "$claim" = claimed ]; then
  (umask 077 && head -c 18 /dev/urandom | base64 >admin-password)
  "$stem" setup --updates off --password-stdin <admin-password
fi
"$repo_dir/scripts/e2e-approve-interfaces.sh" "$PWD"
STEM_API_RATE_LIMIT=5000 \
STEM_AUTH_RATE_LIMIT=${STEM_AUTH_RATE_LIMIT:-200} \
STEM_TLS_CERTS_DIR="$PWD/certs" \
  exec "$stem" web -p "$port" --interface-policy-file "$PWD/interfaces"
