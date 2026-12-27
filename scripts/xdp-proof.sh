#!/usr/bin/env bash
# Throwaway: build with one clang and run the reflector's XDP tests as root.
set -uo pipefail
clang=$1
"$clang" --version | head -1
uname -r
ip -V
git config --global --add safe.directory "$PWD"
make CC="$clang" BPF_CLANG="$clang" dataplane 2>&1 | tail -3
export CC="$clang" CGO_ENABLED=1
pkg=internal/services/orchestrator/dataplane
go test -c -o "$PWD/dataplane.test" "./$pkg" || exit 1
one="$PWD/dataplane.test -test.v -test.count=1 -test.run=^TestReflectorKeepsTheVLANTag$"
cd "$pkg" || exit 1
show='echo "links by netlink: $(ip -br link | wc -l), in /sys: $(ls /sys/class/net | tr "\n" " ")"'
echo "== A: a new network namespace that still has the old /sys"
unshare --net bash -c "ip link set lo up; $show; $one" 2>&1 | grep -vE "^=== " | tail -25
echo "== B: a new network namespace with its own /sys"
unshare --net --mount bash -c "mount -t sysfs sysfs /sys; ip link set lo up; $show; $one" 2>&1 | grep -vE "^=== " | tail -25
echo "== the tests that failed on Fedora without tc and ping"
../../../../dataplane.test -test.count=1 -test.run 'TestIntegrityTrialTellsChangesFromLoss|TestHostTrafficPasses|TestIMIXLossAndLatencyAreMeasured|TestLatencyRunsAtMeasuredThroughput' 2>&1 | grep -E '^(ok|FAIL|PASS|---|    ---)|_test.go' | head -40
