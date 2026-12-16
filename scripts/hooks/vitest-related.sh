#!/usr/bin/env bash
# pre-push: run only the Vitest specs that import the pushed UI sources.
# pre-commit passes repo-relative paths; Vitest runs from ui/.
set -euo pipefail

files=()
for f in "$@"; do
	files+=("${f#ui/}")
done

cd ui
exec node --disable-warning=DEP0205 ./node_modules/vitest/vitest.mjs related --run --passWithNoTests "${files[@]}"
