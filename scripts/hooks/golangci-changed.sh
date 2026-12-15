#!/usr/bin/env bash
# pre-push: golangci-lint on the packages holding the pushed .go files,
# reporting only issues introduced since the branch left origin/main.
# Bash 3.2 safe (macOS /bin/bash): no associative arrays, no mapfile.
set -euo pipefail

pkgs=()
while IFS= read -r d; do
	pkgs+=("./$d")
done < <(for f in "$@"; do dirname "$f"; done | sort -u)

exec golangci-lint run --new-from-merge-base=origin/main "${pkgs[@]}"
