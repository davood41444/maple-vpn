#!/usr/bin/env bash
# Builds MapleVPN.exe: the window with the engine inside, one file. Run engine/build.sh windows first.
set -e
here="$(cd "$(dirname "$0")" && pwd)"
root="${MAPLE_BUILD:?set MAPLE_BUILD to the build folder}"
get() { sed -n "s/^$1=//p" "$here/../version.properties" | tr -d '\r'; }
gzip -9 -c "$root/out/maple-engine.exe" > "$root/out/engine.gz"
MAPLE_BUILD="$root" dotnet build "$here/app/MapleVPN.csproj" -c Release -nologo -v quiet -clp:NoSummary \
  -p:MapleVersion="$(get version)" -p:MapleSource="$(get source)" -p:EngineFile="$root/out/engine.gz"
cp "$root/windows/bin/MapleVPN.exe" "$root/out/MapleVPN.exe"
ls -la "$root/out/MapleVPN.exe"
