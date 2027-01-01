#!/usr/bin/env bash
# Copies our engine code into the sing-box source tree and hooks it in. Run after every change here.
set -e
here="$(cd "$(dirname "$0")" && pwd)"
src="${MAPLE_BUILD:?set MAPLE_BUILD to the build folder}/sing-box"
rm -rf "$src/protocol/smart" "$src/protocol/xhttp" "$src/protocol/dnsline" "$src/protocol/warp" "$src/protocol/home" "$src/maple" && mkdir -p "$src/protocol/smart" "$src/protocol/xhttp" "$src/protocol/dnsline" "$src/protocol/warp" "$src/protocol/home" "$src/maple"
cp "$here"/smart/*.go "$src/protocol/smart/"
cp "$here"/xhttp/*.go "$src/protocol/xhttp/"
cp "$here"/dnsline/*.go "$src/protocol/dnsline/"
cp "$here"/warp/*.go "$src/protocol/warp/"
cp "$here"/home/*.go "$src/protocol/home/"
cp "$here"/xhttp/patch_ech.go.txt "$src/common/tls/maple_ech.go"
cp "$here"/mobile/patch_certificates.go.txt "$src/common/certificate/maple_kept.go"
sed -i 's/range systemCertificates()/range keptCertificates()/' "$src/common/certificate/store.go"
grep -q keptCertificates "$src/common/certificate/store.go" || { echo "the certificate store changed, see mobile/patch_certificates.go.txt"; exit 1; }
for d in core mobile desktop release bridge; do [ -d "$here/$d" ] && cp -r "$here/$d" "$src/maple/$d"; done
if ! grep -q "protocol/smart" "$src/include/registry.go"; then
  sed -i 's#^\t"github.com/sagernet/sing-box/protocol/snell"#\t"github.com/sagernet/sing-box/protocol/smart"\n&#; s#^\tgroup.RegisterURLTest(registry)#&\n\tsmart.RegisterOutbound(registry)#' "$src/include/registry.go"
fi
if ! grep -q "protocol/xhttp" "$src/include/registry.go"; then # for engine/test
  sed -i 's#^\t"github.com/sagernet/sing-box/protocol/snell"#\t"github.com/sagernet/sing-box/protocol/xhttp"\n&#; s#^\tgroup.RegisterURLTest(registry)#&\n\txhttp.RegisterOutbound(registry)#' "$src/include/registry.go"
fi
if ! grep -q "protocol/warp" "$src/include/registry.go"; then # the way through Cloudflare's WARP
  sed -i 's#^\t"github.com/sagernet/sing-box/protocol/vmess"#&\n\t"github.com/sagernet/sing-box/protocol/warp"#; s#^\tgroup.RegisterURLTest(registry)#&\n\twarp.RegisterOutbound(registry)#' "$src/include/registry.go"
fi
if ! grep -q "protocol/home" "$src/include/registry.go"; then # the way through a computer at home
  sed -i 's#^\t"github.com/sagernet/sing-box/protocol/http"#\t"github.com/sagernet/sing-box/protocol/home"\n&#; s#^\tgroup.RegisterURLTest(registry)#&\n\thome.RegisterOutbound(registry)#; s#^\tmixed.RegisterInbound(registry)#&\n\thome.RegisterInbound(registry)#' "$src/include/registry.go"
fi
grep -q "pion/ice/v4 v4.4.11" "$src/go.mod" || (cd "$src" && go get github.com/pion/ice/v4@v4.4.11) # finds the way between two homes
grep -q makiuchi-d/gozxing "$src/go.mod" || (cd "$src" && go get github.com/makiuchi-d/gozxing@v0.1.1) # reads QR codes
grep -q "bamsoftware.com/git/dnstt" "$src/go.mod" || (cd "$src" && go get www.bamsoftware.com/git/dnstt.git/noise@v1.20260501.0 github.com/xtaci/kcp-go/v5@v5.6.8) # the way through DNS
