#!/bin/sh
set -eu

# Run the Playwright suite against a real stem daemon.
#
# The suite needs the daemon, not the Vite dev server. Two things break when it
# is pointed at `npm run dev` on http://localhost:3000:
#
#   1. The session cookies (stem_access, stem_refresh) are Secure. WebKit will
#      not send a Secure cookie to an insecure origin, so every authenticated
#      request 401s, the shell unmounts back to the login overlay, and specs
#      die on "element was detached from the DOM" (#959). Chromium hides this:
#      it treats http://localhost as a trustworthy origin and sends the cookie.
#   2. The dev server serves a development React build, while CI and every
#      shipped binary serve the production bundle embedded in internal/api/ui.
#      A green local run said nothing about the artifact users get.
#
# Both disappear once local runs use the same target CI uses: the daemon, over
# HTTPS, serving the embedded UI. Mirrors seed's scripts/run-e2e.sh.
#
# Arguments are forwarded to Playwright:
#
#   ./scripts/run-e2e.sh --project=webkit
#   ./scripts/run-e2e.sh e2e/help-context.spec.ts
#
# E2E_SKIP_BUILD=1 reuses the current bin/stem and internal/api/ui.

repo_dir=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)
run_dir=$(mktemp -d "${TMPDIR:-/tmp}/stem-e2e.XXXXXX")
server_log=${E2E_SERVER_LOG:-$run_dir/server.log}
server_pid=
firstrun_pid=
restart_pid=
exit_status=0

cleanup() {
  exit_status=$?
  for pid in $server_pid $firstrun_pid $restart_pid; do
    if kill -0 "$pid" 2>/dev/null; then
      kill "$pid" 2>/dev/null || true
      wait "$pid" 2>/dev/null || true
    fi
  done
  if [ "$exit_status" -ne 0 ] && [ -f "$server_log" ]; then
    printf '\nStem E2E server log:\n' >&2
    tail -200 "$server_log" >&2
  fi
  rm -rf "$run_dir"
  trap - EXIT HUP INT TERM
  exit "$exit_status"
}
trap cleanup EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

cd "$repo_dir"

if [ "${E2E_SKIP_BUILD:-0}" != 1 ]; then
  make --no-print-directory build
  ./scripts/build-license-e2e.sh
fi

if [ ! -x ./bin/stem ]; then
  printf '%s\n' 'bin/stem is missing; run without E2E_SKIP_BUILD or build it first' >&2
  exit 1
fi

free_port() {
  # One of the thousand from $1. All are below the ports that the system gives to
  # outgoing connections, which could take one before stem does.
  # ui/e2e/helpers/own-daemon.ts has its ports above these.
  python3 - "$1" <<'PY'
import random
import socket
import sys

first = int(sys.argv[1])
for port in random.sample(range(first, first + 1000), 50):
    with socket.socket() as probe:
        if probe.connect_ex(("127.0.0.1", port)) != 0:
            print(port)
            break
PY
}
port=$(free_port 10000)
"$repo_dir/scripts/e2e-daemon.sh" "$run_dir" "$port" >"$server_log" 2>&1 &
server_pid=$!

# e2e/first-run-setup.spec.ts claims a daemon of its own through the wizard.
# --port is exact, so it fails rather than walking into the suite daemon's range.
firstrun_dir="$run_dir/firstrun"
firstrun_port=$(free_port 11000)
"$repo_dir/scripts/e2e-daemon.sh" "$firstrun_dir" "$firstrun_port" unclaimed >"$run_dir/firstrun.log" 2>&1 &
firstrun_pid=$!

base_url=
attempt=0
while [ "$attempt" -lt 120 ]; do
  # -p is explicit, so the daemon binds exactly $port or exits; it never walks
  # to a neighbour. A scan of a range could find the unclaimed first-run daemon
  # and sign the suite in to that, failing global-setup with a 401.
  if curl -skf "https://127.0.0.1:$port/__version" >/dev/null 2>&1; then
    base_url="https://localhost:$port"
    break
  fi
  if ! kill -0 "$server_pid" 2>/dev/null; then
    wait "$server_pid" || true
    printf '%s\n' 'Stem exited before becoming ready' >&2
    exit 1
  fi
  attempt=$((attempt + 1))
  sleep 0.25
done

if [ -z "$base_url" ]; then
  printf '%s\n' 'Stem did not become ready within 30 seconds' >&2
  exit 1
fi

# HTTPS-only is a product invariant, and it is what makes the origin secure
# enough for WebKit to send the session cookie. The port answers plaintext with
# a 308 to https and nothing else; if it ever served content over plaintext,
# the suite would silently return to the #959 failure mode.
# A third daemon, claimed like the first, for e2e/restart-stem.spec.ts:
# restarting ends every session, so it must not be the suite's daemon.
restart_dir="$run_dir/restart"
restart_port=$(free_port 12000)
"$repo_dir/scripts/e2e-daemon.sh" "$restart_dir" "$restart_port" >"$run_dir/restart.log" 2>&1 &
restart_pid=$!

plain_url="http://${base_url#https://}"
plain_reply=$(curl -s --max-time 2 -o /dev/null -w '%{http_code} %{redirect_url}' "$plain_url/__version" || true)
if [ "$plain_reply" != "308 $base_url/__version" ]; then
  printf '%s\n' "Stem answered plaintext HTTP at $plain_url with '$plain_reply', want a 308 to $base_url/__version" >&2
  exit 1
fi

attempt=0
until curl -skf "https://127.0.0.1:$firstrun_port/__version" >/dev/null 2>&1; do
  if ! kill -0 "$firstrun_pid" 2>/dev/null || [ "$attempt" -ge 120 ]; then
    printf '%s\n' 'The first-run daemon did not become ready' >&2
    tail -50 "$run_dir/firstrun.log" >&2
    exit 1
  fi
  attempt=$((attempt + 1))
  sleep 0.25
done

attempt=0
until curl -skf "https://127.0.0.1:$restart_port/__version" >/dev/null 2>&1; do
  if ! kill -0 "$restart_pid" 2>/dev/null || [ "$attempt" -ge 120 ]; then
    printf '%s\n' 'The restart daemon did not become ready' >&2
    tail -50 "$run_dir/restart.log" >&2
    exit 1
  fi
  attempt=$((attempt + 1))
  sleep 0.25
done

E2E_ADMIN_PASSWORD=$(cat "$run_dir/admin-password")
export E2E_ADMIN_PASSWORD

cd "$repo_dir/ui"
E2E_RESTART_URL="https://localhost:$restart_port" \
E2E_RESTART_PASSWORD="$(cat "$restart_dir/admin-password")" \
E2E_FIRSTRUN_URL="https://localhost:$firstrun_port" \
E2E_FIRSTRUN_DATA_DIR="$firstrun_dir" \
E2E_BASE_URL="$base_url" \
PLAYWRIGHT_IGNORE_HTTPS_ERRORS=true \
  node --disable-warning=DEP0205 ./node_modules/playwright/cli.js test "$@"
