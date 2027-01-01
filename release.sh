#!/usr/bin/env bash
# Builds everything and puts the files of a release, with the signed update list, into $MAPLE_BUILD/release/<version>.
#   release.sh, then publish.sh
# Before: raise "code" and "version" in version.properties, write notes.json, set MAPLE_BUILD and TAGS (README.md).
set -e
here="$(cd "$(dirname "$0")" && pwd)"
root="${MAPLE_BUILD:?see README.md}"
prop() { sed -n "s/^$1=//p" "$here/version.properties" | tr -d '\r'; }
v="$(prop version)"
out="$root/release/$v"
# versions up to 1.12.0 show the notes above the leaf: a long text pushes their Update button under it
python - "$here/notes.json" <<'PY'
import json, sys
long = [k for k, t in json.load(open(sys.argv[1], encoding="utf-8")).items() if len(t) > 90]
if long: sys.exit("notes.json: at most 90 letters, too long in " + ", ".join(long))
PY
[ -f "$here/signing/signing.properties" ] || { echo "signing/ is missing: without the old keys phones refuse the update"; exit 1; }
rm -rf "$out" && mkdir -p "$out"
bash "$here/engine/build.sh" all
bash "$here/windows/build.sh"
(cd "$here/android" && ./gradlew --console=plain -q :app:assembleRelease)
apk="$root/android/app/outputs/apk/release"
cp "$apk/app-arm64-v8a-release.apk" "$out/MapleVPN-$v.apk"
cp "$apk/app-armeabi-v7a-release.apk" "$out/MapleVPN-$v-old-phones.apk"
cp "$apk/app-x86_64-release.apk" "$out/MapleVPN-$v-emulator.apk"
cp "$root/out/MapleVPN.msi" "$out/MapleVPN-$v.msi"
cp "$root/out/MapleBridge.msi" "$out/MapleBridge-$v.msi" # people get it from the panel, not from here
base="$(prop files)"
cd "$root/sing-box"
go run -tags "$TAGS" -ldflags "-checklinkname=0" ./maple/release list "$here/signing/update.key" "$v" "$(prop code)" "$here/notes.json" "${base//VERSION/$v}" \
  "android-arm64-v8a=$out/MapleVPN-$v.apk" "android-armeabi-v7a=$out/MapleVPN-$v-old-phones.apk" "android-x86_64=$out/MapleVPN-$v-emulator.apk" \
  "windows-msi=$out/MapleVPN-$v.msi" > "$out/update.json"
ls -la "$out"
