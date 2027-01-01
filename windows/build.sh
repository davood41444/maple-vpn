#!/usr/bin/env bash
# Builds the windows and packs each with the engine into its installer, MapleVPN.msi and MapleBridge.msi. Run engine/build.sh windows first.
set -e
here="$(cd "$(dirname "$0")" && pwd)"
root="${MAPLE_BUILD:?set MAPLE_BUILD to the build folder}"
get() { sed -n "s/^$1=//p" "$here/../version.properties" | tr -d '\r'; }
MAPLE_BUILD="$root" dotnet build "$here/app/MapleVPN.csproj" -c Release -nologo -v quiet -clp:NoSummary \
  -p:MapleVersion="$(get version)" -p:MapleSource="$(get source)"
cp "$root/windows/bin/MapleVPN.exe" "$root/out/MapleVPN.exe"
python "$here/installer.py" "$root/out/MapleVPN.exe" "$root/out/maple-engine.exe" "$(get version)" "$root/out/MapleVPN.msi"
MAPLE_BUILD="$root" dotnet build "$here/bridge/MapleBridge.csproj" -c Release -nologo -v quiet -clp:NoSummary \
  -p:MapleVersion="$(get version)" -p:MapleSource="$(get source)"
cp "$root/bridge/bin/MapleBridge.exe" "$root/out/MapleBridge.exe"
mkdir -p "$root/out/bridge" && cp "$root/out/maple-engine.exe" "$root/out/bridge/" # the installer writes its name into it
python "$here/installer.py" "$root/out/MapleBridge.exe" "$root/out/bridge/maple-engine.exe" "$(get version)" "$root/out/MapleBridge.msi" --bridge
ls -la "$root"/out/{MapleVPN,MapleBridge,maple-engine}.exe "$root"/out/Maple{VPN,Bridge}.msi
