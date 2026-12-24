#!/usr/bin/env bash
# Builds the window and packs it with the engine into the installer, MapleVPN.msi. Run engine/build.sh windows first.
set -e
here="$(cd "$(dirname "$0")" && pwd)"
root="${MAPLE_BUILD:?set MAPLE_BUILD to the build folder}"
get() { sed -n "s/^$1=//p" "$here/../version.properties" | tr -d '\r'; }
MAPLE_BUILD="$root" dotnet build "$here/app/MapleVPN.csproj" -c Release -nologo -v quiet -clp:NoSummary \
  -p:MapleVersion="$(get version)" -p:MapleSource="$(get source)"
cp "$root/windows/bin/MapleVPN.exe" "$root/out/MapleVPN.exe"
python "$here/installer.py" "$root/out/MapleVPN.exe" "$root/out/maple-engine.exe" "$(get version)" "$root/out/MapleVPN.msi"
ls -la "$root"/out/{MapleVPN,maple-engine}.exe "$root/out/MapleVPN.msi"
