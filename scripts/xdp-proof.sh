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
echo "== format, tidy, cppcheck of the changed files"
clang-format-18 --dry-run --Werror src/reflector/core.c src/dataplane/common/core.c include/stem_packet_path.h tests/c/test_xdp_caps.c && echo format ok
clang-tidy-18 --config-file=.clang-tidy --warnings-as-errors='*' src/reflector/core.c src/dataplane/common/core.c -- -std=c23 -D_GNU_SOURCE -Iinclude 2>&1 | grep -E 'error|warning:' | head -10
echo "== C tests"
make c-test CC="$clang" 2>&1 | grep -aE 'FAIL|only_a_refusal|a_refused|rror:' | head -20
pkg=./internal/services/orchestrator/dataplane
echo "== the log line, with the change"
go test -count=1 -v -run '^TestTheLogWarnsOnlyOfXDPThatWasTried$' "$pkg" 2>&1 | grep -E '^(ok|FAIL|---|    ---)|_test.go|unavailable'
echo "== the old /sys: what the log says now"
go test -c -o "$PWD/dataplane.test" "$pkg" || exit 1
unshare --net bash -c "ip link set lo up; cd $pkg && ../../../../dataplane.test -test.v -test.run ^TestReflectorKeepsTheVLANTag\$/^XDP\$" 2>&1 | grep -E 'level=|WARN|card|---' | head
echo "== a container with a network of its own: its own /sys, then the host's"
for mount in "" "-v /sys:/sys"; do
	echo "docker run $mount"
	# shellcheck disable=SC2086 # no mount, or one with its option
	docker run --rm --privileged $mount -v "$PWD:$PWD" -v /usr:/usr:ro -v /etc/alternatives:/etc/alternatives:ro -w "$PWD/$pkg" ubuntu:latest \
		bash -c "ls /sys/class/net | tr '\\n' ' '; echo; ../../../../dataplane.test -test.v -test.run ^TestReflectorKeepsTheVLANTag\$/^XDP\$" 2>&1 | grep -vE '=== |PACKET_|Worker|promisc' | tail -14
done
echo "== red: always INFO"
sed -i 's/stem_xdp_was_tried(path->xdp_failure.stage) ? LOG_WARN : LOG_INFO/LOG_INFO/' src/reflector/core.c
git diff --stat -- src
make CC="$clang" BPF_CLANG="$clang" dataplane >/dev/null 2>&1
go test -count=1 -v -run '^TestTheLogWarnsOnlyOfXDPThatWasTried$' "$pkg" 2>&1 | grep -E '^(ok|FAIL|---|    ---)'
