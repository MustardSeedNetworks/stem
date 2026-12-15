#!/usr/bin/env bash
# pre-commit: Biome on the staged UI files, run from ui/ so ui/biome.json is
# the root configuration. pre-commit passes repo-relative paths.
set -euo pipefail

files=()
for f in "$@"; do
	files+=("${f#ui/}")
done

cd ui
exec ./node_modules/.bin/biome check --write --no-errors-on-unmatched --files-ignore-unknown=true "${files[@]}"
