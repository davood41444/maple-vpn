#!/bin/bash
# Builds the engine: build.sh android | windows | all. What it needs is in README.md.
set -e
here="$(cd "$(dirname "$0")" && pwd)"
[ -n "$TAGS" ] || { echo "set TAGS, see README.md"; exit 1; }
root="${MAPLE_BUILD:?set MAPLE_BUILD to the build folder}"
bash "$here/sync.sh"
mkdir -p "$root/out"
prop() { sed -n "s/^$1=//p" "$here/../version.properties" | tr -d '\r'; }
core=github.com/sagernet/sing-box/maple/core
flags="-X github.com/sagernet/sing-box/constant.Version=1.14.4 -X $core.Version=$(prop version) -X $core.Code=$(prop code) -X $core.UpdateURL=$(prop updates) -X $core.UpdateKey=$(prop key) -X runtime.godebugDefault=multipathtcp=0,tlssha1=1 -checklinkname=0 -s -w -buildid="
cd "$root/sing-box"
if [ "$1" != windows ]; then
  # Go's start code gets room for the processor's features and a name for C, see mobile/features.c.
  go="$(cygpath -m "$(go env GOROOT)" 2>/dev/null || go env GOROOT)/src/runtime"
  sed 's/^\(GLOBL _rt0_arm64_android_argv(SB),NOPTR,\)$0x20$/\1$0x60/' "$go/rt0_android_arm64.s" > "$root/out/start.s"
  grep -q '^GLOBL _rt0_arm64_android_argv(SB),NOPTR,$0x60$' "$root/out/start.s" || { echo "Go's start code changed, see mobile/features.c"; exit 1; }
  printf 'package runtime\n\n//go:cgo_export_static _rt0_arm64_android_argv maple_argv\n' > "$root/out/start.go"
  echo "{\"Replace\": {\"$go/rt0_android_arm64.s\": \"$root/out/start.s\", \"$go/maple_android_arm64.go\": \"$root/out/start.go\"}}" > "$root/out/overlay.json"
  GOFLAGS="-overlay=$root/out/overlay.json" JAVA_HOME="${JAVA_HOME:-C:/Program Files/Android/Android Studio/jbr}" gomobile bind -o "$root/out/maple.aar" -target android/arm64,android/arm,android/amd64 -androidapi 24 \
    -javapkg=vpn.maple -libname=maple -trimpath -buildvcs=false -ldflags "$flags" -tags "$TAGS,with_low_memory,maple_features" ./maple/mobile
fi
if [ "$1" != android ]; then
  CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -buildvcs=false -tags "$TAGS" -ldflags "$flags" -o "$root/out/maple-engine.exe" ./maple/desktop
fi
ls -la "$root"/out/maple*
