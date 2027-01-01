// Package core is everything the Android and the Windows app share: a small build of the sing-box engine with our path
// chooser, the subscription profile, problem reports and updates.
package core

import (
	"context"

	"github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter/certificate"
	"github.com/sagernet/sing-box/adapter/endpoint"
	"github.com/sagernet/sing-box/adapter/inbound"
	"github.com/sagernet/sing-box/adapter/outbound"
	boxservice "github.com/sagernet/sing-box/adapter/service"
	"github.com/sagernet/sing-box/dns"
	"github.com/sagernet/sing-box/dns/transport"
	"github.com/sagernet/sing-box/dns/transport/fakeip"
	"github.com/sagernet/sing-box/dns/transport/hosts"
	"github.com/sagernet/sing-box/protocol/anytls"
	"github.com/sagernet/sing-box/protocol/block"
	"github.com/sagernet/sing-box/protocol/direct"
	"github.com/sagernet/sing-box/protocol/dnsline"
	"github.com/sagernet/sing-box/protocol/group"
	"github.com/sagernet/sing-box/protocol/home"
	"github.com/sagernet/sing-box/protocol/hysteria2"
	"github.com/sagernet/sing-box/protocol/mixed"
	"github.com/sagernet/sing-box/protocol/shadowsocks"
	"github.com/sagernet/sing-box/protocol/shadowtls"
	"github.com/sagernet/sing-box/protocol/smart"
	"github.com/sagernet/sing-box/protocol/trojan"
	"github.com/sagernet/sing-box/protocol/tuic"
	"github.com/sagernet/sing-box/protocol/tun"
	"github.com/sagernet/sing-box/protocol/vless"
	"github.com/sagernet/sing-box/protocol/vmess"
	"github.com/sagernet/sing-box/protocol/warp"
	"github.com/sagernet/sing-box/protocol/xhttp"
	_ "github.com/sagernet/sing-box/transport/v2rayquic" // makes the QUIC protocols available
)

// registries: only what a server of ours may offer. Every protocol left out makes the download smaller.
func registries(ctx context.Context) context.Context {
	in := inbound.NewRegistry()
	tun.RegisterInbound(in)
	mixed.RegisterInbound(in)
	home.RegisterInbound(in)

	out := outbound.NewRegistry()
	direct.RegisterOutbound(out)
	block.RegisterOutbound(out)
	group.RegisterSelector(out)
	group.RegisterURLTest(out)
	smart.RegisterOutbound(out)
	shadowsocks.RegisterOutbound(out)
	shadowtls.RegisterOutbound(out)
	vmess.RegisterOutbound(out)
	vless.RegisterOutbound(out)
	trojan.RegisterOutbound(out)
	anytls.RegisterOutbound(out)
	hysteria2.RegisterOutbound(out)
	tuic.RegisterOutbound(out)
	xhttp.RegisterOutbound(out)
	dnsline.RegisterOutbound(out)
	warp.RegisterOutbound(out)
	home.RegisterOutbound(out)

	resolvers := dns.NewTransportRegistry()
	transport.RegisterTCP(resolvers)
	transport.RegisterUDP(resolvers)
	transport.RegisterTLS(resolvers)
	transport.RegisterHTTPS(resolvers)
	hosts.RegisterTransport(resolvers)
	registerLocalDNS(resolvers)
	fakeip.RegisterTransport(resolvers)

	return box.Context(ctx, in, out, endpoint.NewRegistry(), resolvers, boxservice.NewRegistry(), certificate.NewRegistry())
}
