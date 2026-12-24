#!/usr/bin/env bash
# Copies our engine code into the sing-box source tree and hooks it in. Run after every change here.
set -e
here="$(cd "$(dirname "$0")" && pwd)"
src="${MAPLE_BUILD:?set MAPLE_BUILD to the build folder}/sing-box"
rm -rf "$src/protocol/smart" "$src/maple" && mkdir -p "$src/protocol/smart" "$src/maple"
cp "$here"/smart/*.go "$src/protocol/smart/"
for d in core mobile desktop release; do [ -d "$here/$d" ] && cp -r "$here/$d" "$src/maple/$d"; done
if ! grep -q "protocol/smart" "$src/include/registry.go"; then
  sed -i 's#^\t"github.com/sagernet/sing-box/protocol/snell"#\t"github.com/sagernet/sing-box/protocol/smart"\n&#; s#^\tgroup.RegisterURLTest(registry)#&\n\tsmart.RegisterOutbound(registry)#' "$src/include/registry.go"
fi
grep -q makiuchi-d/gozxing "$src/go.mod" || (cd "$src" && go get github.com/makiuchi-d/gozxing@v0.1.1) # reads QR codes
