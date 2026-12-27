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
echo "== the test that failed"
go test -v -count=1 -run 'TestReflectorKeepsTheVLANTag' ./internal/services/orchestrator/dataplane 2>&1 | tail -60
echo "== the program's own tests"
make c-test-xdp CC="$clang" BPF_CLANG="$clang" STEM_REQUIRE_BPF=1 2>&1 | tail -30
echo "== both packages"
go test -count=1 -skip TestStartWithoutRawSocketAccessReportsPermission \
	./internal/services/orchestrator/dataplane ./internal/reflector/dataplane 2>&1 |
	grep -E '^(ok|FAIL|---|    ---)|unavailable' | sort | uniq -c | head -60
