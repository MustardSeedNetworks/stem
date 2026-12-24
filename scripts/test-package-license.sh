#!/bin/sh
#
# What the installed .deb does to a license: a removed trial stays used through an
# update and a removal, a license that cannot be removed holds up neither the
# service nor a removal, and only a purge deletes the record. Needs sudo, systemd,
# apt, a build in bin/stem, and a host that has no Stem: it purges the package
# afterwards.
set -eu

repo_dir=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)
data=/var/lib/stem

if [ -e /usr/bin/stem ] || [ -e "$data" ]; then
  printf '%s\n' 'Stem is or was installed here; run this on a host without it' >&2
  exit 2
fi

run_dir=$(mktemp -d "${TMPDIR:-/tmp}/stem-license.XXXXXX")

cleanup() {
  exit_status=$?
  trap - EXIT HUP INT TERM
  if [ "$exit_status" -ne 0 ]; then
    sudo journalctl -u stem --no-pager -n 40 >&2 || true
  fi
  apt purge -y -q stem >/dev/null 2>&1 || true
  sudo rm -rf "$run_dir"
  exit "$exit_status"
}
trap cleanup EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

fail() {
  printf '%s\n' "$*" >&2
  exit 1
}

installed() {
  sudo stem "$@"
}

apt() {
  sudo env DEBIAN_FRONTEND=noninteractive apt-get "$@"
}

package() {
  apt "$@" -y -q >"$run_dir/apt.log" 2>&1 || {
    cat "$run_dir/apt.log" >&2
    fail "apt-get $* failed"
  }
}

wait_ready() {
  attempt=0
  until curl -skf https://127.0.0.1:8444/health/ready >"$run_dir/ready.json" 2>/dev/null; do
    [ "$attempt" -lt 120 ] || fail "$1: the service is not ready after 30 s"
    attempt=$((attempt + 1))
    sleep 0.25
  done
}

trial_is_used() {
  if installed license --trial >"$run_dir/trial.log" 2>&1; then
    fail "$1: a new trial started"
  fi
  grep -q 'already had a license or a trial' "$run_dir/trial.log" || {
    cat "$run_dir/trial.log" >&2
    fail "$1: the trial is refused for another reason"
  }
  printf 'ok: %s: no second trial\n' "$1"
}

cd "$repo_dir"
./scripts/build-test-package.sh 0.0.1 "$run_dir/older.deb"
./scripts/build-test-package.sh 0.0.2 "$run_dir/newer.deb"

# The service changes a license only for an administrator, so it needs one.
package install "$run_dir/older.deb"
sudo systemctl stop stem
installed setup --generate-password --updates off >/dev/null
sudo systemctl start stem
wait_ready 'installed'
installed license --trial >/dev/null
installed license --deactivate
trial_is_used 'trial removed'

package install "$run_dir/newer.deb"
[ "$(dpkg-query -W -f '${Version}' stem)" = 0.0.2 ] || fail 'the package was not updated'
wait_ready 'updated'
trial_is_used 'updated'

package remove stem
[ ! -e /usr/bin/stem ] || fail 'the package was not removed'
package install "$run_dir/newer.deb"
wait_ready 'installed again'
trial_is_used 'removed and installed again'

# A directory where the license was: no record can replace it.
sudo systemctl stop stem
sudo rm -f "$data/.license"
sudo install -d -m 0700 -o stem -g stem "$data/.license"
sudo systemctl start stem
wait_ready 'damaged license'
if installed license --deactivate >/dev/null 2>&1; then
  fail 'the damaged license was removed; the rest would prove nothing'
fi
jq -e '.status == "ready" and .checks.license.status == "warning"' "$run_dir/ready.json" >/dev/null ||
  fail "damaged license: $(cat "$run_dir/ready.json")"
installed status | grep -q '^Warning: *license: ' || fail 'stem status does not warn'
installed support-bundle -o "$run_dir/bundle.tar.gz" >/dev/null
sudo tar -xzf "$run_dir/bundle.tar.gz" -O --wildcards '*status.json' |
  jq -e '.warnings[0].check == "license"' >/dev/null || fail 'the support bundle does not warn'
printf '%s\n' 'ok: damaged license: the service is ready and warns'

package remove stem
[ ! -e /usr/bin/stem ] || fail 'a license that cannot be removed held up the removal'
sudo test -d "$data/.license" || fail 'the removal touched the data'
package purge stem
[ ! -e "$data" ] || fail 'the purge left the data'
printf '%s\n' 'ok: damaged license: removed and purged all the same'

package install "$run_dir/newer.deb"
sudo systemctl stop stem
installed license --trial >/dev/null || fail 'the purge left the record of the trial'
installed license --deactivate
package purge stem
[ ! -e "$data" ] || fail 'the purge left the record'
printf '%s\n' 'ok: a purge deletes the record'
