#!/bin/sh
#
# Run the specs that need a dataplane against a real stem on a real link.
#
# The suite's daemon (scripts/run-e2e.sh, and ci.yml's e2e job) is CGO-free and
# unlicensed, so nothing on it can start a test. This builds the bench those
# specs ask for on one Linux host: a veth pair whose far end sits in its own
# network namespace with `stem reflect` on it, and a test master on the near end
# holding a trial licence. Needs sudo, for the namespace, the link and the raw
# sockets, and a CGO build (`make build`, or `make dataplane` and `make quick`).
#
#   ./scripts/run-e2e-dataplane.sh [playwright options]
#
# It runs every spec that needs the bench, and license-end.spec.ts, whose daemon
# is built here; -g narrows it.
#
# E2E_SKIP_BUILD=1 reuses the current bin/stem.
set -eu

repo_dir=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)
near=stem-e2e0
far=stem-e2e1
netns=stem-e2e-peer
near_ip=192.0.2.1
# The test port's first address, in a network that the reflector has no way back to.
near_ip_elsewhere=198.51.100.1
far_ip=192.0.2.2
# The same reflector under a second address, for a campaign of two devices.
far_ip2=192.0.2.3
# Another machine with the reflector's address, on another port of the test master.
decoy=stem-e2e2
decoy_ns=stem-e2e-decoy

if [ "$(uname -s)" != Linux ]; then
  printf '%s\n' 'the dataplane is Linux only; run this on a Linux host' >&2
  exit 2
fi

run_dir=$(mktemp -d "${TMPDIR:-/tmp}/stem-e2e-dataplane.XXXXXX")
master_pid=

cleanup() {
  exit_status=$?
  trap - EXIT HUP INT TERM
  if [ -n "$master_pid" ] && kill "$master_pid" 2>/dev/null; then
    wait "$master_pid" 2>/dev/null || true
  fi
  # The peer's processes are the namespace's only ones.
  sudo ip netns pids "$netns" 2>/dev/null | xargs -r sudo kill 2>/dev/null || true
  sudo ip netns del "$netns" 2>/dev/null || true
  sudo ip netns del "$decoy_ns" 2>/dev/null || true
  sudo ip link del "$decoy" 2>/dev/null || true
  sudo umount "/sys/class/net/$near/speed" 2>/dev/null || true
  sudo ip link del "$near" 2>/dev/null || true
  if [ "$exit_status" -ne 0 ]; then
    for log in master peer reflect; do
      printf '\n%s log:\n' "$log" >&2
      # The page polls /stats four times a second, which would bury the rest.
      grep -v 'pattern=/api/v1/stats' "$run_dir/$log.log" 2>/dev/null | tail -100 >&2 || true
    done
  fi
  rm -rf "$run_dir"
  exit "$exit_status"
}
trap cleanup EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

cd "$repo_dir"
if [ "${E2E_SKIP_BUILD:-0}" != 1 ]; then
  make --no-print-directory build
fi
# This job has Go, which the suite's container does not.
"$repo_dir/scripts/build-license-e2e.sh"

sudo ip netns add "$netns"
sudo ip link add "$near" type veth peer name "$far" netns "$netns"
# The kernel would give the link an IPv6 address a second after it comes up, and
# Chrome aborts a page load in progress when the host's addresses change.
sudo ip link set "$near" addrgenmode none
sudo ip addr add "$near_ip_elsewhere/24" dev "$near"
sudo ip addr add "$near_ip/29" dev "$near"
sudo ip link set "$near" up
# A veth claims 10 Gb/s, which no software generator fills with small frames, and
# a test the master cannot drive is inconclusive (stem#2549). ethtool
# cannot set a veth's speed, so give the dataplane a line rate it can reach.
printf '20\n' >"$run_dir/speed"
sudo mount --bind "$run_dir/speed" "/sys/class/net/$near/speed"
sudo ip netns exec "$netns" ip addr add "$far_ip/29" dev "$far"
sudo ip netns exec "$netns" ip addr add "$far_ip2/29" dev "$far"
sudo ip netns exec "$netns" ip link set lo up
sudo ip netns exec "$netns" ip link set "$far" up

# The routes lead to the other machine, so only what keeps to the test interface finds
# the reflector. Answers come in where the routes would not send, which rp_filter=1 drops.
sudo ip netns add "$decoy_ns"
sudo ip link add "$decoy" type veth peer name far netns "$decoy_ns"
sudo ip link set "$decoy" addrgenmode none
sudo ip link set "$decoy" up
sudo ip netns exec "$decoy_ns" ip addr add "$far_ip/29" dev far
sudo ip netns exec "$decoy_ns" ip link set far up
sudo ip route add "$far_ip/32" dev "$decoy" src "$near_ip"
sudo sysctl -qw "net.ipv4.conf.$near.rp_filter=2"

wait_ready() {
  attempt=0
  until "$@" >/dev/null 2>&1; do
    if [ "$attempt" -ge 120 ]; then
      printf 'not ready after 30 s: %s\n' "$*" >&2
      exit 1
    fi
    attempt=$((attempt + 1))
    sleep 0.25
  done
}

# Both daemons run as this user, with only the capabilities a packaged install
# grants the service. Root is needed just to enter the namespace.
sudo setcap cap_net_raw,cap_net_admin=ep "$repo_dir/bin/stem"
in_netns() {
  sudo ip netns exec "$netns" sudo -u "$(id -un)" env STEM_DATA_DIR="$run_dir/peer" "$@"
}

# The peer: a daemon of its own, told to reflect from its command line.
mkdir -m 0700 "$run_dir/peer"
in_netns "$repo_dir/scripts/e2e-daemon.sh" "$run_dir/peer" 8444 >"$run_dir/peer.log" 2>&1 &
wait_ready in_netns curl -skf https://127.0.0.1:8444/health/ready
in_netns "$repo_dir/bin/stem" reflect -i "$far" >"$run_dir/reflect.log" 2>&1 &
pairing_code=$(in_netns "$repo_dir/scripts/e2e-pairing-code.py" "$run_dir/peer/admin-password" "$far_ip")

# The test master, on a trial licence: every standard it runs is a Pro one.
mkdir -m 0700 "$run_dir/master"
STEM_DATA_DIR="$run_dir/master" "$repo_dir/bin/stem" license --trial >"$run_dir/trial.log" 2>&1 || {
  cat "$run_dir/trial.log" >&2
  exit 1
}
port=$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1]); s.close()')
"$repo_dir/scripts/e2e-daemon.sh" "$run_dir/master" "$port" >"$run_dir/master.log" 2>&1 &
master_pid=$!

wait_ready curl -skf "https://127.0.0.1:$port/health/ready"

# One daemon, one run at a time: a run owns the daemon, so one worker.
cd "$repo_dir/ui"
E2E_ADMIN_PASSWORD=$(cat "$run_dir/master/admin-password") \
E2E_BASE_URL="https://localhost:$port" \
PLAYWRIGHT_IGNORE_HTTPS_ERRORS=true \
STEM_E2E_REFLECTOR=1 \
STEM_E2E_DATA_DIR="$run_dir/master" \
STEM_E2E_RUN_PLAN_INTERFACE=$near \
STEM_E2E_RUN_PLAN_PEER=$far_ip \
STEM_E2E_RUN_PLAN_PEER2=$far_ip2 \
STEM_E2E_PAIRING_CODE=$pairing_code \
  npx playwright test --workers=1 "$@" \
  e2e/api-guide.spec.ts e2e/api-tokens.spec.ts e2e/campaigns.spec.ts e2e/devices.spec.ts \
  e2e/history-run.spec.ts e2e/license-end.spec.ts e2e/module-runs.spec.ts e2e/reflector-run.spec.ts e2e/run-plan.spec.ts \
  e2e/run-report.spec.ts e2e/run-verdict.spec.ts
