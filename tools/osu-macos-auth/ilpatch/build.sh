#!/bin/sh
set -eu

cd "$(dirname "$0")"
dotnet build -c Release --nologo -v:q
echo "built: $(pwd)/bin/Release/net9.0/patcher.dll"
