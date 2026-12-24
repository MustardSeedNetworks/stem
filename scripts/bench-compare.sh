#!/usr/bin/env bash
#
# bench-compare.sh - guard the reflect hot path against throughput regressions.
#
# Builds and runs bench/bench_reflect.c twice on the SAME machine, in the same
# job: once for the working tree, once for a baseline revision. Compares
# packets-per-second per case and fails if any case regresses by more than the
# allowed percentage.
#
# Why same-runner A/B rather than a committed baseline figure:
#
#   Absolute packets-per-second is a property of the machine, not of the code.
#   GitHub's hosted runners vary by CPU model and by how loaded the host is, so
#   a number recorded on one runner false-positives on the next. Measuring both
#   revisions on the machine in front of us cancels that out. It also means a
#   genuine improvement re-baselines itself the moment it merges -- there is no
#   recorded constant to remember to update, which is the step such schemes
#   always skip.
#
# A run whose change cannot reach the benchmark is skipped once both sides are
# built and the binaries compare identical: identical code measured twice
# reports the runner, not the code, and that is where every false failure has
# come from.
#
# The gate fails closed. A build that does not compile, a binary that does not
# run, output that cannot be parsed, or a case of the baseline that is missing
# and not named in RETIRED_CASES are all failures -- a perf gate that silently
# no-ops is the --passWithNoTests failure mode with a longer feedback loop.
#
# Usage:
#   scripts/bench-compare.sh [baseline-ref]
#
# Environment:
#   BENCH_MAX_REGRESSION_PCT  allowed slowdown per case (default 15)
#   BENCH_RUNS                measurements per side, best taken (default 30)
#   CC                        compiler (default gcc)

set -euo pipefail

BASELINE_REF="${1:-}"
MAX_REGRESSION="${BENCH_MAX_REGRESSION_PCT:-15}"
# Measurements per side. 30, not 15, because the hosted runner still produced
# a false failure at 15 on #1122: an unrelated Go/CI-only change measured
# reflect_inplace_v4 at -16.6% while every other case was within 0.8%.
# Thirty keeps the same blocking 15% threshold while giving both sides twice
# as many chances to observe the documented fast mode (#1123).
#
# 15, not 3, was the previous floor because the machine -- not the case -- is
# what moves (#965).
#
# On an idle KVM guest, 30 back-to-back runs of one binary put EVERY case in one
# of two modes, and a whole run lands in the same mode at once:
#
#   reflect_inplace_v4        93.5M - 175.1M pps      1.87x
#   reflect_mode_mac_v4      233.3M - 351.4M pps      1.51x
#   reflect_mode_all_csum_v4  18.5M -  25.2M pps      1.36x
#   reflect_netally_probe     61.7M -  85.8M pps      1.39x
#
# So this was never a property of reflect_inplace_v4, which is why singling that
# case out as advisory did not stop the gate false-failing on three different
# cases in one day. Best-of-N is the right estimator -- interference only makes a
# run slower, so the fastest observation is the closest to what the code can do
# -- but a side that never happens to sample the fast mode reads as a
# regression, and at N=3 that is common.
#
# Measured over 100 interleaved A/B rounds of identical code, sliding windows,
# counting windows where any case read worse than -15%:
#
#   N=3    8 of 98 windows false-fail   worst -18.2%
#   N=5    1 of 96                      worst -15.1%
#   N=7    0 of 94                      worst -13.6%
#   N=9    0 of 92                      worst  -1.4%
#   N=15   0 of 86                      worst  -1.4%
#
# N=9 is where the margin collapses to noise; 15 is chosen over 9 because the
# hosted runners are shared and noisier than the guest these numbers came from.
#
# A median-of-paired-ratios estimator was measured on the same data and is
# worse (18 of 98 false-fails at N=3, 0 at N=9 but worst -9.9%): the two sides
# of a round are sequential, not simultaneous, so the mode can flip between
# them and the pairing buys nothing.
BENCH_RUNS="${BENCH_RUNS:-30}"

# Cases that a change took out on purpose, with the reason. They measured functions
# that the reflector does not run: reflect_frame() is what it calls for each frame,
# and the frame_* cases measure that (#2686).
export RETIRED_CASES="reflect_inplace_v4 reflect_mode_mac_v4 reflect_mode_mac_ip_v4
reflect_mode_all_csum_v4 reflect_ipv6 reflect_ipv6_csum reflect_netally_probe"

CC="${CC:-gcc}"

REPO_ROOT="$(git rev-parse --show-toplevel)"
cd "$REPO_ROOT"

# Matches the Makefile's C flags, minus -march=native: the baseline and the
# working tree must be built identically, and -march=native is fine here only
# because both builds happen on this same machine. It is dropped anyway so the
# comparison does not change meaning if the runner class changes.
BENCH_CFLAGS=(
  -D_GNU_SOURCE -D_DEFAULT_SOURCE -std=c23
  # Keep unrelated cases from moving across cache-line boundaries when one
  # reflect function changes; best-of-N cannot remove fixed layout variance.
  -Wall -Wextra -Wpedantic -O3 -falign-functions=32 -falign-loops=32
  -pthread -Iinclude
)
BENCH_SRCS=(
  bench/bench_reflect.c
  src/reflector/packet.c
  src/reflector/netally.c
  src/reflector/util.c
)

WORKDIR="$(mktemp -d)"
BASELINE_TREE="$WORKDIR/baseline"
cleanup() {
  if [ -d "$BASELINE_TREE" ]; then
    git worktree remove --force "$BASELINE_TREE" >/dev/null 2>&1 || true
  fi
  rm -rf "$WORKDIR"
}
trap cleanup EXIT

# Builds the benchmark in $1 to a binary labelled $2.
build_bench() {
  local tree="$1" label="$2"
  echo "==> building benchmark for $label"
  if ! ( cd "$tree" && "$CC" "${BENCH_CFLAGS[@]}" -o "$WORKDIR/bench_$label" \
           "${BENCH_SRCS[@]}" -pthread -lm ); then
    echo "FAIL: benchmark did not compile for $label" >&2
    exit 1
  fi
}

# Runs the $1 binary once, appending "name pps" records to its sample file.
sample_bench() {
  local label="$1" round="$2"
  local raw="$WORKDIR/raw_${label}_${round}"
  if ! "$WORKDIR/bench_$label" >"$raw" 2>/dev/null; then
    echo "FAIL: benchmark did not run cleanly for $label (round $round)" >&2
    exit 1
  fi
  # Only the BENCH records; anything else on stdout is ignored, not trusted.
  awk '$1 == "BENCH" && NF == 3 { print $2, $3 }' "$raw" >>"$WORKDIR/all_$label"
}

# Measures both sides, INTERLEAVED, and writes the best result per case.
#
# Two separate problems make a single measurement per side unusable, and they
# need different answers (#965):
#
#   Within a side: the machine is bimodal, and every case moves with it. The
#   same binary, run back to back on an idle machine, lands each whole run in
#   a fast or a slow mode -- 1.36x to 1.87x apart depending on the case, with
#   no code difference at all. Best-of-N fixes that, because interference only
#   ever makes a run slower, so the fastest observation is the closest to what
#   the code can do. It needs enough rounds for both sides to sample the fast
#   mode; see BENCH_RUNS above for how 15 was chosen.
#
#   Across sides: the machine drifts during the job. Measuring all of the
#   baseline and then all of the current made that drift look like a
#   regression -- one observed round had all six other cases "regress" by
#   16-23% simultaneously, which no code change can do. Interleaving puts both
#   sides in the same time window so a slow patch hits them equally, and the
#   order alternates each round so neither side is permanently second.
measure_both() {
  : >"$WORKDIR/all_baseline"
  : >"$WORKDIR/all_current"

  echo "==> measuring, best of $BENCH_RUNS interleaved rounds"
  for round in $(seq 1 "$BENCH_RUNS"); do
    if [ $((round % 2)) -eq 1 ]; then
      sample_bench baseline "$round"
      sample_bench current "$round"
    else
      sample_bench current "$round"
      sample_bench baseline "$round"
    fi
  done

  for label in baseline current; do
    awk '{ if (!($1 in best) || $2 > best[$1]) best[$1] = $2 }
         END { for (name in best) print name, best[name] }' \
      "$WORKDIR/all_$label" | sort >"$WORKDIR/$label.txt"

    if [ ! -s "$WORKDIR/$label.txt" ]; then
      echo "FAIL: benchmark produced no BENCH records for $label" >&2
      echo "--- raw output ---" >&2
      cat "$WORKDIR/raw_${label}_1" >&2
      exit 1
    fi
  done
}

if [ -z "$BASELINE_REF" ]; then
  git fetch --quiet origin main 2>/dev/null || true
  BASELINE_REF="$(git merge-base HEAD origin/main 2>/dev/null || echo '')"
  if [ -z "$BASELINE_REF" ]; then
    echo "FAIL: could not determine a baseline revision (no merge-base with origin/main)" >&2
    exit 1
  fi
fi

echo "baseline: $BASELINE_REF"
echo "current:  $(git rev-parse HEAD)"
echo "allowed regression: ${MAX_REGRESSION}%"

if ! git worktree add --detach --quiet "$BASELINE_TREE" "$BASELINE_REF"; then
  echo "FAIL: could not check out baseline revision $BASELINE_REF" >&2
  exit 1
fi

# The benchmark may not exist on the baseline -- it does not on the commit that
# introduces it. That is not a regression, and it is not a reason to pass
# silently either: report it and skip the comparison for this run only.
if [ ! -f "$BASELINE_TREE/bench/bench_reflect.c" ]; then
  echo
  echo "SKIP: the baseline revision predates bench/bench_reflect.c."
  echo "      Nothing to compare against; the gate becomes effective from the"
  echo "      next change to the reflect path."
  build_bench "$REPO_ROOT" current
  : >"$WORKDIR/all_current"
  for round in $(seq 1 "$BENCH_RUNS"); do sample_bench current "$round"; done
  awk '{ if (!($1 in best) || $2 > best[$1]) best[$1] = $2 }
       END { for (name in best) print name, best[name] }' \
    "$WORKDIR/all_current" | sort >"$WORKDIR/current.txt"
  echo
  echo "current measurements:"
  awk '{ printf "  %-26s %15.0f pps\n", $1, $2 }' "$WORKDIR/current.txt"
  exit 0
fi

build_bench "$BASELINE_TREE" baseline
build_bench "$REPO_ROOT" current

# Most runs have nothing to measure. `merge_group` forces every path filter in
# ci.yml to `true`, so this gate runs on every queued PR whatever it touched,
# and both sides are then the same code compiled twice. Measuring that can only
# report the machine: run 34687252273 compared trees differing by ten lines of
# package-lock.json and called reflect_mode_mac_ip_v4 -25.0% and
# reflect_mode_mac_v4 -27.3%, which ejected a bot PR from the merge queue.
# Best-of-N cannot fix this -- there is no signal to recover (#1198).
#
# Identical binaries cannot regress, so say so and stop. The condition is
# proof, not a guess: both are built here, with the same compiler and flags,
# from relative paths, so any change that reaches the measured code changes the
# bytes. Comparing the binaries rather than a path list matters: a Y.1731 or
# Y.1564 fix under src/ or include/ never reaches the benchmark, yet a path
# check measured it and a fast baseline sample ejected it from the queue
# (#1697).
if cmp -s "$WORKDIR/bench_baseline" "$WORKDIR/bench_current"; then
  echo
  echo "IDENTICAL: the benchmark binaries built from both sides are identical,"
  echo "           so this change cannot have moved the reflect path and there"
  echo "           is nothing to measure."
  exit 0
fi

measure_both

echo
MAX_REGRESSION="$MAX_REGRESSION" awk '
  FNR == NR { base[$1] = $2; next }
  {
    cur[$1] = $2
  }
  END {
    limit = ENVIRON["MAX_REGRESSION"] + 0
    retired = ENVIRON["RETIRED_CASES"]
    gsub(/[[:space:]]+/, " ", retired)
    failed = 0
    printf "%-26s %15s %15s %9s\n", "case", "baseline pps", "current pps", "change"
    for (name in base) {
      if (!(name in cur) && index(" " retired " ", " " name " ")) {
        printf "%-26s %15.0f %15s %9s\n", name, base[name], "RETIRED", "ok"
        continue
      }
      if (!(name in cur)) {
        printf "%-26s %15.0f %15s %9s\n", name, base[name], "MISSING", "FAIL"
        failed = 1
        continue
      }
      if (base[name] <= 0) {
        printf "%-26s %15s %15.0f %9s\n", name, "INVALID", cur[name], "FAIL"
        failed = 1
        continue
      }
      delta = (cur[name] - base[name]) / base[name] * 100
      regressed = (delta < -limit)
      verdict = regressed ? "FAIL" : "ok"
      if (regressed) failed = 1
      printf "%-26s %15.0f %15.0f %8.1f%% %s\n", name, base[name], cur[name], delta, verdict
    }
    for (name in cur) {
      if (!(name in base)) {
        printf "%-26s %15s %15.0f %9s\n", name, "(new)", cur[name], "ok"
      }
    }
    if (failed) {
      printf "\nFAIL: a reflect-path case regressed by more than %d%%.\n", limit
      print  "If this is a deliberate trade-off, say so in the PR body and raise"
      print  "BENCH_MAX_REGRESSION_PCT for that job -- do not silence the gate."
      exit 1
    }
    print "\nOK: no reflect-path case regressed beyond the allowed margin."
  }
' "$WORKDIR/baseline.txt" "$WORKDIR/current.txt"
