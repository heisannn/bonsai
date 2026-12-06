#!/usr/bin/env bash
# Regenerates internal/pp/testdata (vendored maps + golden JSON) from ppy/osu.
# Usage: tools/pporacle/generate.sh [path-to-ppy-osu]
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
bonsai="$(cd "$here/../.." && pwd)"
osu="$(cd "${1:-${OSU_DIR:-$bonsai/../../ppy/osu}}" && pwd)"
testdata="$bonsai/internal/pp/testdata"

copy_maps() {
  local mode="$1" src="$2"; shift 2
  mkdir -p "$testdata/maps/$mode"
  for name in "$@"; do
    cp "$osu/$src/$name.osu" "$testdata/maps/$mode/$name.osu"
  done
}

rm -rf "$testdata/maps" "$testdata/golden"
copy_maps osu osu.Game.Rulesets.Osu.Tests/Resources/Testing/Beatmaps \
  diffcalc-test zero-length-sliders very-fast-slider nan-slider 801165 old-stacking repeat-slider multi-segment-slider
copy_maps taiko osu.Game.Rulesets.Taiko/Resources/Testing/Beatmaps \
  diffcalc-test diffcalc-test-strong slider-generating-drumroll slider-conversion-v14 slider-conversion-v6
copy_maps catch osu.Game.Rulesets.Catch.Tests/Resources/Testing/Beatmaps \
  diffcalc-test basic-hyperdash hardrock-repeat-slider hardrock-stream tiny-ticks v8-tick-distance 871815
copy_maps mania osu.Game.Rulesets.Mania.Tests/Resources/Testing/Beatmaps \
  diffcalc-test 4K 7K 1450162 4869637 mania-slider

# ppy/osu's hardcoded star ratings come from x86-64; arm64 libm drifts in the 6th decimal.
platform="${PPORACLE_PLATFORM:-linux/amd64}"
commit="$(git -C "$osu" rev-parse HEAD 2>/dev/null || echo unknown)"

docker run --rm \
  -e OSU_COMMIT="$commit" \
  -v "$osu:/osu:ro" \
  -v "$here:/oracle:ro" \
  -v "$testdata:/testdata" \
  -v "pporacle-nuget-${platform//\//-}:/root/.nuget/packages" \
  --platform "$platform" \
  mcr.microsoft.com/dotnet/sdk:10.0 \
  bash /oracle/container.sh
