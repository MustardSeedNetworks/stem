#!/bin/sh
#
# The installed .deb must run without libxdp. dnf removes it as an unused
# dependency even when Stem refuses its own removal, and a program that needed
# it to start could then not finish the update it refused for (D-STEM-169).
#
# This installs the package, and has the service run one short test over a veth
# pair: with libxdp on AF_XDP, without it on AF_PACKET, and on AF_XDP again once
# it is back, without a restart. It also turns pairing on and checks that the port
# of paired tests answers, and that a link's entered speed decides what starts. Needs sudo, systemd, apt, a CGO build in
# bin/stem, and a host that has no Stem: it purges the package afterwards.
set -eu

repo_dir=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)
near=stem-pkg0
far=stem-pkg1
netns=stem-pkg-peer
far_ip=192.0.2.6

if [ -e /usr/bin/stem ]; then
  printf '%s\n' 'Stem is installed here; run this on a host without it' >&2
  exit 2
fi

run_dir=$(mktemp -d "${TMPDIR:-/tmp}/stem-package.XXXXXX")

cleanup() {
  exit_status=$?
  trap - EXIT HUP INT TERM
  if [ "$exit_status" -ne 0 ]; then
    sudo journalctl -u stem --no-pager -n 60 >&2 || true
    tail -n 30 "$run_dir"/*.log >&2 || true
  fi
  sudo ip netns pids "$netns" 2>/dev/null | xargs -r sudo kill 2>/dev/null || true
  sudo ip netns del "$netns" 2>/dev/null || true
  sudo ip link del "$near" 2>/dev/null || true
  sudo env DEBIAN_FRONTEND=noninteractive apt-get purge -y -q stem >/dev/null 2>&1 || true
  sudo apt-get install -y -q libxdp1 >/dev/null 2>&1 || true
  sudo rm -rf "$run_dir"
  exit "$exit_status"
}
trap cleanup EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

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

installed() {
  sudo stem "$@"
}

# The package as .goreleaser.yml describes it, around this build.
cd "$repo_dir"
python3 - "$run_dir/nfpm.yaml" <<'PY'
import sys
import yaml

with open(".goreleaser.yml", encoding="utf-8") as f:
    package = yaml.safe_load(f)["nfpms"][0]
config = {k: package[k] for k in ("maintainer", "description", "section", "priority", "contents", "scripts", "deb")}
config |= {
    "name": "stem", "version": "0.0.1", "arch": "amd64", "platform": "linux",
    "depends": package["overrides"]["deb"]["dependencies"],
}
config["contents"].append({"src": "bin/stem", "dst": "/usr/bin/stem", "file_info": {"mode": 0o755}})
with open(sys.argv[1], "w", encoding="utf-8") as f:
    yaml.safe_dump(config, f)
PY
go run github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.49.2 package -f "$run_dir/nfpm.yaml" -p deb -t "$run_dir/stem.deb"
sudo env DEBIAN_FRONTEND=noninteractive apt-get install -y -q "$run_dir/stem.deb"
sudo systemctl stop stem
head -c 18 /dev/urandom | base64 >"$run_dir/password"
installed setup --username admin --updates off --password-stdin <"$run_dir/password" >/dev/null
sudo systemctl start stem
wait_ready curl -skf https://127.0.0.1:8444/health/ready

sudo ip netns add "$netns"
sudo ip link add "$near" type veth peer name "$far" netns "$netns"
sudo ip addr add 192.0.2.5/30 dev "$near"
sudo ip link set "$near" up
sudo ip netns exec "$netns" ip addr add "$far_ip/30" dev "$far"
sudo ip netns exec "$netns" ip link set lo up
sudo ip netns exec "$netns" ip link set "$far" up

# The peer is the build itself, as in run-e2e-dataplane.sh.
sudo setcap cap_net_raw,cap_net_admin=ep "$repo_dir/bin/stem"
in_netns() {
  sudo ip netns exec "$netns" sudo -u "$(id -un)" env STEM_DATA_DIR="$run_dir/peer" "$@"
}
mkdir -m 0700 "$run_dir/peer"
in_netns "$repo_dir/scripts/e2e-daemon.sh" "$run_dir/peer" 8444 >"$run_dir/peer.log" 2>&1 &
wait_ready in_netns curl -skf https://127.0.0.1:8444/health/ready
in_netns "$repo_dir/bin/stem" reflect -i "$far" >"$run_dir/reflect.log" 2>&1 &

installed license --trial
installed interface approve "$near"

# session_port checks that the installed reflector answers the port of paired tests.
# The service runs in its data directory without STEM_DATA_DIR, as no other test does.
session_port() {
  if ! timeout 5 python3 -c 'import socket; socket.create_connection(("192.0.2.5", 3842), 5)'; then
    printf '%s: port 3842 does not answer\n' "$1" >&2
    exit 1
  fi
  printf 'ok: %s: port 3842 answers\n' "$1"
}

python3 - "$run_dir/password" <<'PY'
import json
import ssl
import sys
import urllib.request

# The service made its own certificate.
context = ssl._create_unverified_context()
headers = {"Content-Type": "application/json"}


def call(method, path, body=None):
    request = urllib.request.Request(
        "https://127.0.0.1:8444" + path,
        method=method,
        data=None if body is None else json.dumps(body).encode(),
        headers=headers,
    )
    with urllib.request.urlopen(request, context=context) as answer:
        return json.load(answer)


with open(sys.argv[1], encoding="utf-8") as f:
    password = f.read().strip()
login = call("POST", "/api/v1/auth/login", {"username": "admin", "password": password})
headers["Authorization"] = "Bearer " + login["token"]
headers["X-Csrf-Token"] = call("GET", "/api/v1/auth/csrf-token")["token"]
headers["X-Stem-Step-Up"] = call("POST", "/api/v1/auth/step-up", {"password": password})["token"]
call("POST", "/api/v1/reflector/pairing", {"host": "192.0.2.5"})
PY
session_port 'pairing turned on'

# service_at CIR tests a service of that many Mbps, into result.json and test.log.
service_at() {
  installed test -t y1564_config -i "$near" --peer "$far_ip" --cir "$1" -d 1 --warmup 0 \
    --frame-sizes 1518 --json >"$run_dir/result.json" 2>"$run_dir/test.log" || true
}

# link_speed checks a link entered as 50 Mbps: a service it carries is sent, and one
# it cannot carry is refused for that reason. The verdict does not matter here.
link_speed() {
  service_at 10
  if ! jq -e 'any(.. | objects | .framesTx // 0; . > 0)' "$run_dir/result.json" >/dev/null; then
    printf '%s: a service of 10 Mbps was not sent on a link of 50 Mbps\n' "$1" >&2
    exit 1
  fi
  service_at 200
  if ! grep -q 'a 50 Mbps link carries at most' "$run_dir/result.json" "$run_dir/test.log"; then
    printf '%s: a service of 200 Mbps was not refused for the 50 Mbps of its link\n' "$1" >&2
    exit 1
  fi
  printf 'ok: %s: 10 Mbps sent, 200 Mbps refused on a link of 50\n' "$1"
}

installed interface speed "$near" 50
link_speed 'link speed entered'

# expect WHAT PATH REASON runs a test and compares the path its frames took. The
# verdict does not matter here.
expect() {
  installed test -t rfc2544_throughput -i "$near" --peer "$far_ip" -d 1 --warmup 0 \
    --frame-sizes 512 --json >"$run_dir/result.json" 2>"$run_dir/test.log" || true
  got=$(jq -rc 'first(.. | objects | .packetPath // empty) | [.path, .fallbackReason // "none"] | join(" ")' \
    "$run_dir/result.json")
  if [ "$got" != "$2 $3" ]; then
    printf '%s: the test ran on "%s", want "%s"\n' "$1" "$got" "$2 $3" >&2
    exit 1
  fi
  printf 'ok: %s: %s\n' "$1" "$got"
}

expect 'with libxdp' xdp none

sudo dpkg --remove --force-depends libxdp1
if ldconfig -p | grep -q 'libxdp\.so\.1 '; then
  printf '%s\n' 'libxdp is still installed; nothing was tested' >&2
  exit 1
fi
sudo systemctl restart stem
wait_ready curl -skf https://127.0.0.1:8444/health/ready
session_port 'after a restart'
link_speed 'after a restart'
installed version
expect 'without libxdp' af_packet library_missing

sudo env DEBIAN_FRONTEND=noninteractive apt-get install -y -q libxdp1
expect 'libxdp installed again, no restart' xdp none
