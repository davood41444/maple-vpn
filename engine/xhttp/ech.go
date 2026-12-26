package xhttp

import (
	"context"
	"net"

	"github.com/sagernet/sing-box/common/tls"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
)

// secure opens a TLS connection. With ECH the name of our website is encrypted, and only a name of the CDN is readable on
// the way. The CDN changes its key now and then: it then answers with the new one, which is used from there on.
func (o *Outbound) secure(ctx context.Context, d N.Dialer, server M.Socksaddr) (net.Conn, error) {
	for try := 0; ; try++ {
		o.mu.Lock()
		config := o.tls.Clone()
		o.mu.Unlock()
		raw, err := d.DialContext(ctx, N.NetworkTCP, server)
		if err != nil {
			return nil, err
		}
		conn, key, err := tls.ECHHandshake(ctx, raw, config)
		if err == nil {
			return conn, nil
		}
		raw.Close()
		if try > 0 || key == nil {
			return nil, err // never without ECH: that would show the name
		}
		o.mu.Lock()
		if c, ok := o.tls.(tls.ECHCapableConfig); ok {
			c.SetECHConfigList(key)
		}
		o.mu.Unlock()
	}
}
