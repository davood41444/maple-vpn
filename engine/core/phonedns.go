package core

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strings"
	"time"

	"github.com/sagernet/sing-box/adapter"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/dns"
	"github.com/sagernet/sing-box/dns/transport/local"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
	"github.com/sagernet/sing/service"

	mDNS "github.com/miekg/dns"
)

// phoneDNS asks the DNS servers of the network the phone is using: sites that go around the VPN need the answers of
// the local provider. sing-box itself has a "local" resolver for every system except Android.
type phoneDNS struct {
	dns.TransportAdapter
	dialer  N.Dialer
	network adapter.NetworkManager
}

func registerLocalDNS(registry *dns.TransportRegistry) {
	dns.RegisterTransport[option.LocalDNSServerOptions](registry, C.DNSTypeLocal, func(ctx context.Context, logger log.ContextLogger, tag string, options option.LocalDNSServerOptions) (adapter.DNSTransport, error) {
		if Platform != "android" {
			return local.NewTransport(ctx, logger, tag, options)
		}
		dialer, err := dns.NewLocalDialer(ctx, options)
		if err != nil {
			return nil, err
		}
		return &phoneDNS{TransportAdapter: dns.NewTransportAdapterWithLocalOptions(C.DNSTypeLocal, tag, options), dialer: dialer,
			network: service.FromContext[adapter.NetworkManager](ctx)}, nil
	})
}

func (t *phoneDNS) Start(adapter.StartStage, *adapter.Scope) error { return nil }
func (t *phoneDNS) Reset()                                         {}

func (t *phoneDNS) ExchangeAsync(ctx context.Context, message *mDNS.Msg, callback func(*mDNS.Msg, error)) {
	go func() { callback(t.Exchange(ctx, message)) }()
}

func (t *phoneDNS) Exchange(ctx context.Context, message *mDNS.Msg) (*mDNS.Msg, error) {
	var servers, six []string
	if i := t.network.DefaultNetworkInterface(); i != nil {
		for _, s := range i.DNSServers {
			if strings.Contains(s, ":") {
				six = append(six, s)
			} else {
				servers = append(servers, s)
			}
		}
	}
	if servers = append(servers, six...); len(servers) == 0 {
		return nil, errors.New("this network has no DNS server")
	}
	var last error
	for attempt := range max(3, len(servers)) {
		answer, err := t.ask(ctx, N.NetworkUDP, servers[attempt%len(servers)], message)
		if err == nil && answer.Truncated {
			answer, err = t.ask(ctx, N.NetworkTCP, servers[attempt%len(servers)], message)
		}
		if err == nil {
			return answer, nil
		}
		if last = err; ctx.Err() != nil {
			break
		}
	}
	return nil, last
}

func (t *phoneDNS) ask(ctx context.Context, network, server string, message *mDNS.Msg) (*mDNS.Msg, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	query := message.Copy()
	query.Id = mDNS.Id()
	raw, err := query.Pack()
	if err != nil {
		return nil, err
	}
	conn, err := t.dialer.DialContext(ctx, network, M.ParseSocksaddrHostPort(server, 53))
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { conn.SetDeadline(time.Now()) })()
	if network == N.NetworkTCP {
		raw = append(binary.BigEndian.AppendUint16(nil, uint16(len(raw))), raw...)
	}
	if _, err = conn.Write(raw); err != nil {
		return nil, err
	}
	for {
		if raw, err = readDNS(conn, network); err != nil {
			return nil, err
		}
		answer := &mDNS.Msg{}
		if answer.Unpack(raw) == nil && answer.Id == query.Id {
			answer.Id = message.Id
			return answer, nil
		}
	}
}

func readDNS(conn net.Conn, network string) ([]byte, error) {
	if network == N.NetworkTCP {
		var size [2]byte
		if _, err := io.ReadFull(conn, size[:]); err != nil {
			return nil, err
		}
		raw := make([]byte, binary.BigEndian.Uint16(size[:]))
		_, err := io.ReadFull(conn, raw)
		return raw, err
	}
	raw := make([]byte, 4096)
	n, err := conn.Read(raw)
	return raw[:n], err
}
