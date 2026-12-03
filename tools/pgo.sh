#!/usr/bin/env bash
# With arguments, merge CPU profiles captured from representative server loads.
# Without arguments, profile the existing generation and mob-tick benchmarks.
set -euo pipefail
cd "$(dirname "$0")/.."

scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
if (($# == 0)); then
  go test -pgo=off ./internal/server/world -run '^$' -bench '^BenchmarkOverworldGenerate$' \
    -benchtime=30s -cpuprofile="$scratch/generation.pprof" -o "$scratch/world.test"
  go test -pgo=off ./internal/server -run '^$' -bench '^BenchmarkTickMobs$' \
    -benchtime=30s -cpuprofile="$scratch/tick.pprof" -o "$scratch/server.test"
  set -- "$scratch/generation.pprof" "$scratch/tick.pprof"
fi

# A failed capture or merge must leave the previous build input intact.
# pprof can exit successfully after loading only some of its inputs.
for profile in "$@"; do
  go tool pprof -proto "$profile" > /dev/null
done
go tool pprof -proto "$@" > "$scratch/default.pgo"
test -s "$scratch/default.pgo"

# Cumulative CPU time includes application frames that only appear as callers.
module=$(go list -m)
if ! go tool pprof -top -symbolize=none -trim=false -nodecount=0 \
  -sample_index=cpu -unit=nanoseconds "$scratch/default.pgo" |
  awk -v prefix="$module/" '
    $1 == "flat" && $4 == "cum" { rows = 1 }
    rows && $4 + 0 > 0 && index($6, prefix) == 1 { found = 1 }
    END { exit !found }
  '; then
  echo "Merged profile has no CPU samples for $module" >&2
  exit 1
fi

mv "$scratch/default.pgo" default.pgo
