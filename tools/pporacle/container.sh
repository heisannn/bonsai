#!/usr/bin/env bash
# Runs inside mcr.microsoft.com/dotnet/sdk:10.0. /osu is read-only, so build from a copy.
set -euo pipefail

mkdir -p /work/osu /work/pporacle
cd /osu
tar --exclude=bin --exclude=obj -cf - \
  Directory.Build.props app.manifest osu.licenseheader CodeAnalysis global.json \
  osu.Game osu.Game.Rulesets.Osu osu.Game.Rulesets.Taiko osu.Game.Rulesets.Catch osu.Game.Rulesets.Mania \
  | tar -xf - -C /work/osu
cp /oracle/pporacle.csproj /oracle/Program.cs /work/pporacle/

export DOTNET_CLI_TELEMETRY_OPTOUT=1 DOTNET_NOLOGO=1
dotnet run -c Release --project /work/pporacle -- /testdata /osu
