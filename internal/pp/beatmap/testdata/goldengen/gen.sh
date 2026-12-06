#!/usr/bin/env bash
# Regenerates internal/pp/beatmap/testdata/golden from ppy/osu, on the same
# linux/amd64 image as tools/pporacle so libm results match the pp oracle.
# Usage: internal/pp/beatmap/testdata/goldengen/gen.sh [path-to-ppy-osu]
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
testdata="$(cd "$here/.." && pwd)"
pp="$(cd "$testdata/../.." && pwd)"
osu="$(cd "${1:-${OSU_DIR:-$pp/../../../../ppy/osu}}" && pwd)"
platform="${PPORACLE_PLATFORM:-linux/amd64}"

rm -rf "$testdata/golden"
mkdir -p "$testdata/golden"

docker run --rm \
  -v "$osu:/osu:ro" \
  -v "$here:/gen:ro" \
  -v "$testdata/maps:/maps:ro" \
  -v "$pp/testdata/maps:/shared:ro" \
  -v "$testdata/golden:/golden" \
  -v "pporacle-nuget-${platform//\//-}:/root/.nuget/packages" \
  --platform "$platform" \
  mcr.microsoft.com/dotnet/sdk:10.0 \
  bash -c '
    set -euo pipefail
    mkdir -p /work/osu /work/gen
    cd /osu
    tar --exclude=bin --exclude=obj -cf - Directory.Build.props app.manifest osu.licenseheader CodeAnalysis global.json osu.Game osu.Game.Rulesets.Osu osu.Game.Rulesets.Taiko osu.Game.Rulesets.Catch osu.Game.Rulesets.Mania | tar -xf - -C /work/osu
    cp /gen/goldengen.csproj /gen/Program.cs /work/gen/
    export DOTNET_CLI_TELEMETRY_OPTOUT=1 DOTNET_NOLOGO=1
    dotnet run -c Release --project /work/gen -- /maps /golden /shared
  '
