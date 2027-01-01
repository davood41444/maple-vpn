package home

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"sync"
	"time"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/common/dialer"
	"github.com/sagernet/sing-box/common/tls"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	E "github.com/sagernet/sing/common/exceptions"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
	"github.com/sagernet/sing/service"

	"github.com/sagernet/quic-go"
)

type Options struct {
	option.DialerOptions
	option.OutboundTLSOptionsContainer
	URI     string   `json:"uri"`     // where phones and bridges meet
	Servers []string `json:"servers"` // address:port of it, tried one after the other
}

const (
	idleTime = 60 * time.Second // without connections, then the line is closed
	askTime  = 12 * time.Second // for the whole question to the panel, which waits for the bridge
	restTime = 20 * time.Second // after the panel said that no bridge is there
)

func RegisterOutbound(registry *outbound.Registry) {
	outbound.Register[Options](registry, Type, NewOutbound)
}

var (
	_ adapter.Outbound                = (*Outbound)(nil)
	_ adapter.InterfaceUpdateListener = (*Outbound)(nil)
)

type Outbound struct {
	outbound.Adapter
	ctx     context.Context
	logger  log.ContextLogger
	dialer  N.Dialer
	dns     adapter.DNSRouter
	tls     tls.Config
	uri     *url.URL
	servers []M.Socksaddr

	mu      sync.Mutex
	line    *line
	opening *opening
	server  int       // that worked last
	bad     string    // the bridge that did not work last
	rest    time.Time // until then no bridge is there
}

type opening struct {
	done chan struct{}
	line *line
	err  error
}

func NewOutbound(ctx context.Context, router adapter.Router, logger log.ContextLogger, tag string, options Options) (adapter.Outbound, error) {
	d, err := dialer.New(ctx, options.DialerOptions, false)
	if err != nil {
		return nil, err
	}
	o := &Outbound{Adapter: outbound.NewAdapterWithDialerOptions(Type, tag, []string{N.NetworkTCP}, options.DialerOptions), ctx: ctx, logger: logger, dialer: d, dns: service.FromContext[adapter.DNSRouter](ctx)}
	if o.uri, err = url.Parse(options.URI); err != nil || o.uri.Host == "" {
		return nil, E.New("home: no meeting point")
	}
	for _, s := range options.Servers {
		a, err := netip.ParseAddrPort(s)
		if err != nil {
			return nil, E.Cause(err, "address of the meeting point")
		}
		o.servers = append(o.servers, M.SocksaddrFromNetIP(a))
	}
	if len(o.servers) == 0 {
		return nil, E.New("home: no address of the meeting point")
	}
	if o.uri.Scheme == "https" {
		config := option.OutboundTLSOptions{}
		if options.TLS != nil {
			config = *options.TLS
		}
		config.Enabled = true
		if config.ServerName == "" {
			config.ServerName = o.uri.Hostname()
		}
		if o.tls, err = tls.NewClientWithOptions(tls.ClientOptions{Context: ctx, Logger: logger, ServerAddress: o.servers[0].AddrString(), Options: config}); err != nil {
			return nil, err
		}
		o.tls.SetNextProtos([]string{"http/1.1"})
	}
	return o, nil
}

func (o *Outbound) Start(stage adapter.StartStage, scope *adapter.Scope) error {
	if stage == adapter.StartStateInitialize {
		scope.Add(func() error { o.reset(); return nil })
	}
	return nil
}

func (o *Outbound) InterfaceUpdated(context.Context) { o.reset() }

// reset: the network has changed, the old line leads nowhere.
func (o *Outbound) reset() {
	o.mu.Lock()
	l := o.line
	o.line, o.rest, o.bad = nil, time.Time{}, ""
	o.mu.Unlock()
	if l != nil {
		l.close()
	}
}

func (o *Outbound) ListenPacket(context.Context, M.Socksaddr) (net.PacketConn, error) {
	return nil, os.ErrInvalid
}

// DialContext opens a connection from the bridge to one of our servers.
func (o *Outbound) DialContext(ctx context.Context, network string, destination M.Socksaddr) (net.Conn, error) {
	if N.NetworkName(network) != N.NetworkTCP || !destination.IsIP() {
		return nil, E.New("home: only TCP to an address")
	}
	l, err := o.take(ctx)
	if err != nil {
		return nil, err
	}
	s, err := l.conn.OpenStreamSync(ctx)
	if err == nil {
		err = writeDoor(s, destination.String())
	}
	if err != nil {
		l.give()
		return nil, err
	}
	return &conn{Stream: s, line: l}, nil
}

type conn struct {
	*quic.Stream
	line *line
	once sync.Once
}

func (c *conn) LocalAddr() net.Addr  { return c.line.conn.LocalAddr() }
func (c *conn) RemoteAddr() net.Addr { return c.line.conn.RemoteAddr() }
func (c *conn) CloseWrite() error    { return c.Stream.Close() }

func (c *conn) Read(b []byte) (int, error) {
	n, err := c.Stream.Read(b)
	if e := (*quic.StreamError)(nil); errors.As(err, &e) && !e.Remote { // we have closed it ourselves, that is no problem
		err = net.ErrClosed
	}
	return n, err
}

func (c *conn) Close() error {
	c.Stream.CancelRead(0)
	err := c.Stream.Close()
	c.once.Do(c.line.give)
	return err
}

// line is the call with one bridge.
type line struct {
	conn   *quic.Conn
	socket *socket

	mu    sync.Mutex
	users int
	idle  *time.Timer
	over  bool
}

func (l *line) join() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.over || l.conn.Context().Err() != nil {
		return false
	}
	l.users++
	if l.idle != nil {
		l.idle.Stop()
		l.idle = nil
	}
	return true
}

func (l *line) give() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.users--; l.users == 0 && !l.over {
		l.idle = time.AfterFunc(idleTime, func() {
			l.mu.Lock()
			unused := l.users == 0
			l.over = l.over || unused // nobody may join any more
			l.mu.Unlock()
			if unused {
				l.close()
			}
		})
	}
}

func (l *line) close() {
	l.mu.Lock()
	l.over = true
	if l.idle != nil {
		l.idle.Stop()
	}
	l.mu.Unlock()
	l.conn.CloseWithError(0, "")
}

// take returns the line with one user more, and opens it if there is none. Everybody waits for the same opening.
func (o *Outbound) take(ctx context.Context) (*line, error) {
	for {
		o.mu.Lock()
		if l := o.line; l != nil {
			if l.join() {
				o.mu.Unlock()
				return l, nil
			}
			o.line = nil
		}
		if time.Now().Before(o.rest) {
			o.mu.Unlock()
			return nil, errNobody
		}
		w := o.opening
		if w == nil {
			w = &opening{done: make(chan struct{})}
			o.opening = w
			go o.open(w)
		}
		o.mu.Unlock()
		select {
		case <-w.done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if w.err != nil {
			return nil, w.err
		}
		if w.line.join() {
			return w.line, nil
		}
	}
}

var (
	errNobody = errors.New("home: no bridge is there")
	errSilent = errors.New("home: the bridge does not answer")
)

func (o *Outbound) open(w *opening) {
	var bridge string
	for range 2 { // the second time with another bridge, if there is one
		start := time.Now()
		if w.line, bridge, w.err = o.connect(); w.err == nil || errors.Is(w.err, errNobody) || o.ctx.Err() != nil {
			o.logger.Debug("home: bridge ", bridge, " after ", time.Since(start).Round(time.Millisecond), ", ", w.err)
			break
		}
		o.logger.Debug("home: bridge ", bridge, ": ", w.err)
		o.mu.Lock()
		o.bad = bridge
		o.mu.Unlock()
	}
	o.mu.Lock()
	o.opening = nil
	if w.err == nil {
		o.line, o.bad = w.line, ""
		w.line.give0()
	} else if errors.Is(w.err, errNobody) {
		o.rest = time.Now().Add(restTime)
	}
	o.mu.Unlock()
	close(w.done)
}

// give0 starts the clock of a line that nobody uses yet: whoever wanted it may have gone.
func (l *line) give0() {
	l.mu.Lock()
	l.users++
	l.mu.Unlock()
	l.give()
}

func (o *Outbound) connect() (l *line, bridge string, err error) {
	s, err := open(o.ctx, o.dialer, nil)
	if err != nil {
		return nil, "", err
	}
	defer func() {
		if err != nil {
			s.close()
		}
	}()
	p, err := s.party(s.ways(o.ctx, o.resolve))
	if err != nil {
		return nil, "", err
	}
	o.mu.Lock()
	question := struct {
		Side
		Not string `json:"not,omitempty"`
	}{p.Side, o.bad}
	o.mu.Unlock()
	var answer struct {
		Side
		Bridge string `json:"bridge"`
	}
	if err = o.ask(question, &answer); err != nil {
		p.agent.Close()
		return nil, "", err
	}
	c, err := p.call(o.ctx, answer.Side, false)
	if err != nil {
		return nil, answer.Bridge, err
	}
	context.AfterFunc(c.Context(), s.close)
	return &line{conn: c, socket: s}, answer.Bridge, nil
}

func (o *Outbound) resolve(ctx context.Context, name string) (netip.Addr, error) {
	return lookup(ctx, o.dns, name)
}

func lookup(ctx context.Context, dns adapter.DNSRouter, name string) (netip.Addr, error) {
	if a, err := netip.ParseAddr(name); err == nil {
		return a, nil
	}
	var found []netip.Addr
	var err error
	if dns != nil {
		options := adapter.DNSQueryOptions{}
		if m := service.FromContext[adapter.NetworkManager](ctx); m != nil {
			if d := m.DefaultOptions().DomainResolveOptions; d.Transport != nil {
				options = d
			}
		}
		found, err = dns.Lookup(ctx, name, options)
	} else {
		found, err = net.DefaultResolver.LookupNetIP(ctx, "ip4", name)
	}
	for _, a := range found {
		if a = a.Unmap(); a.Is4() {
			return a, nil
		}
	}
	if err == nil {
		err = E.New("no address of ", name)
	}
	return netip.Addr{}, err
}

// ask brings our side to the panel, which returns with that of a bridge.
func (o *Outbound) ask(question, answer any) (err error) {
	body, err := json.Marshal(question)
	if err != nil {
		return err
	}
	o.mu.Lock()
	first := o.server
	o.mu.Unlock()
	for i := range o.servers {
		n := (first + i) % len(o.servers)
		if err = o.post(o.servers[n], body, answer); err == nil || errors.Is(err, errNobody) || errors.Is(err, errSilent) {
			o.mu.Lock()
			o.server = n
			o.mu.Unlock()
			return
		}
		if o.ctx.Err() != nil {
			return
		}
	}
	return
}

func (o *Outbound) post(server M.Socksaddr, body []byte, answer any) error {
	ctx, cancel := context.WithTimeout(o.ctx, askTime)
	defer cancel()
	open, stop := context.WithTimeout(ctx, 4*time.Second)
	defer stop()
	c, err := o.dialer.DialContext(open, N.NetworkTCP, server)
	if err != nil {
		return err
	}
	defer c.Close()
	if o.tls != nil {
		if c, err = tls.ClientHandshake(open, c, o.tls); err != nil {
			return err
		}
		defer c.Close()
	}
	defer context.AfterFunc(ctx, func() { c.Close() })()
	r, err := http.NewRequest(http.MethodPost, o.uri.String(), bytes.NewReader(body))
	if err != nil {
		return err
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("User-Agent", "Mozilla/5.0")
	r.Close = true
	if err = r.Write(c); err != nil {
		return err
	}
	w, err := http.ReadResponse(bufio.NewReader(c), r)
	if err != nil {
		return err
	}
	defer w.Body.Close()
	switch w.StatusCode {
	case http.StatusOK:
		return json.NewDecoder(io.LimitReader(w.Body, 16<<10)).Decode(answer)
	case http.StatusNoContent, http.StatusForbidden, http.StatusNotFound, http.StatusTooManyRequests: // or not for this user
		return errNobody
	case http.StatusGatewayTimeout:
		return errSilent
	}
	return E.New("home: the panel says ", w.Status)
}
