// Package warp is a way to our own servers through Cloudflare's WARP network: IP packets travel inside one long request
// of ordinary HTTPS (MASQUE over HTTP/2, the wire format is that of usque, MIT, github.com/Diniboy1123/usque). It needs
// no address and no website of ours that could be blocked.
//
// The outbound is only the cable: another outbound names it as its "detour" and speaks its protocol inside, so that the
// traffic still leaves from our server. Whoever left from WARP itself would leave inside of Iran.
package warp

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/common/dialer"
	"github.com/sagernet/sing-box/common/tls"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing-box/transport/wireguard"
	E "github.com/sagernet/sing/common/exceptions"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"

	"golang.org/x/net/http2"
)

const Type = "warp"

type Options struct {
	option.DialerOptions
	option.OutboundTLSOptionsContainer
	Servers    []string `json:"servers"` // address:port, tried one after the other
	Names      []string `json:"names"`   // only for the eyes of others: their server takes any, its key decides
	PrivateKey string   `json:"private_key"`
	Peer       string   `json:"peer"`    // SHA-256 of the key of their server
	Address    []string `json:"address"` // ours inside of WARP
}

const (
	mtu      = 1280
	openWait = 4 * time.Second  // for one server
	attempts = 6                // in a row; behind one address are many machines and not all of them know WARP
	idleTime = 60 * time.Second // without connections, then the line is closed
	deafTime = 4 * time.Second  // packets went out and nothing came back: ask whether the line is alive
	pingWait = 4 * time.Second
	queue    = 128 // packets on their way out
)

func RegisterOutbound(registry *outbound.Registry) {
	outbound.Register[Options](registry, Type, New)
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
	names   []tls.Config
	servers []M.Socksaddr
	address []netip.Prefix

	mu      sync.Mutex
	line    *line
	opening *opening
	server  int // those that worked last
	name    int
}

type opening struct {
	done chan struct{}
	line *line
	err  error
}

func New(ctx context.Context, router adapter.Router, logger log.ContextLogger, tag string, options Options) (adapter.Outbound, error) {
	d, err := dialer.New(ctx, options.DialerOptions, false)
	if err != nil {
		return nil, err
	}
	o := &Outbound{Adapter: outbound.NewAdapterWithDialerOptions(Type, tag, []string{N.NetworkTCP}, options.DialerOptions), ctx: ctx, logger: logger, dialer: d}
	for _, s := range options.Servers {
		a, err := netip.ParseAddrPort(s)
		if err != nil {
			return nil, E.Cause(err, "server of WARP")
		}
		o.servers = append(o.servers, M.SocksaddrFromNetIP(a))
	}
	if len(o.servers) == 0 {
		return nil, E.New("no server of WARP")
	}
	for _, s := range options.Address {
		a, err := netip.ParseAddr(s)
		if err != nil {
			return nil, E.Cause(err, "address in WARP")
		}
		o.address = append(o.address, netip.PrefixFrom(a, a.BitLen()))
	}
	config := option.OutboundTLSOptions{}
	if options.TLS != nil {
		config = *options.TLS
	}
	config.Enabled = true
	pin, err := base64.StdEncoding.DecodeString(options.Peer)
	if err != nil || len(pin) != 32 {
		return nil, E.New("bad key of WARP's server")
	}
	config.CertificatePublicKeySHA256 = [][]byte{pin}
	certificate, key, err := identity(options.PrivateKey)
	if err != nil {
		return nil, E.Cause(err, "key for WARP")
	}
	config.ClientCertificate, config.ClientKey = []string{certificate}, []string{key}
	if len(options.Names) == 0 {
		options.Names = []string{"consumer-masque.cloudflareclient.com"}
	}
	for _, name := range options.Names {
		config.ServerName = name
		c, err := tls.NewClientWithOptions(tls.ClientOptions{Context: ctx, Logger: logger, ServerAddress: o.servers[0].AddrString(), Options: config})
		if err != nil {
			return nil, err
		}
		c.SetNextProtos([]string{http2.NextProtoTLS})
		o.names = append(o.names, c)
	}
	return o, nil
}

// identity wraps the registered key in a certificate, which says nothing else.
func identity(private string) (certificate, key string, err error) {
	der, err := base64.StdEncoding.DecodeString(private)
	if err != nil {
		return
	}
	k, err := x509.ParseECPrivateKey(der)
	if err != nil {
		return
	}
	now := time.Now()
	t := &x509.Certificate{SerialNumber: big.NewInt(0), NotBefore: now.Add(-48 * time.Hour), NotAfter: now.Add(365 * 24 * time.Hour)}
	c, err := x509.CreateCertificate(rand.Reader, t, t, &ecdsa.PublicKey{Curve: k.Curve, X: k.X, Y: k.Y}, k)
	if err != nil {
		return
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c})), string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der})), nil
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
	o.line = nil
	o.mu.Unlock()
	if l != nil {
		l.close(net.ErrClosed)
	}
}

// DialContext opens a connection inside of WARP, to one of our servers.
func (o *Outbound) DialContext(ctx context.Context, network string, destination M.Socksaddr) (net.Conn, error) {
	if N.NetworkName(network) != N.NetworkTCP || !destination.IsIP() {
		return nil, E.New("warp: only TCP to an address")
	}
	l, err := o.take(ctx)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(l.run, cancel)()
	inner, err := l.device.DialContext(ctx, N.NetworkTCP, destination)
	if err != nil {
		l.give(nil)
		return nil, err
	}
	c := &conn{Conn: inner, line: l}
	if !l.keep(c) {
		c.Close()
		return nil, net.ErrClosed
	}
	return c, nil
}

func (o *Outbound) ListenPacket(ctx context.Context, destination M.Socksaddr) (net.PacketConn, error) {
	return nil, os.ErrInvalid
}

type conn struct {
	net.Conn
	line *line
	once sync.Once
}

func (c *conn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	return n, c.line.explain(err)
}

func (c *conn) Write(b []byte) (int, error) {
	n, err := c.Conn.Write(b)
	return n, c.line.explain(err)
}

func (c *conn) Close() error {
	err := c.Conn.Close()
	c.once.Do(func() { c.line.give(c) })
	return err
}

func (c *conn) SetDeadline(t time.Time) error      { return c.until(c.Conn.SetDeadline, t) }
func (c *conn) SetReadDeadline(t time.Time) error  { return c.until(c.Conn.SetReadDeadline, t) }
func (c *conn) SetWriteDeadline(t time.Time) error { return c.until(c.Conn.SetWriteDeadline, t) }

func (c *conn) until(set func(time.Time) error, t time.Time) error {
	err := set(t)
	if c.line.run.Err() != nil { // the line has ended meanwhile
		c.Conn.SetDeadline(past)
	}
	return err
}

var past = time.Unix(1, 0)

// explain: whoever still waits for something when the line ends is woken by a deadline, see end.
func (l *line) explain(err error) error {
	if err != nil && l.run.Err() != nil {
		return net.ErrClosed
	}
	return err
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

func (o *Outbound) open(w *opening) {
	o.mu.Lock()
	server, name := o.server, o.name
	o.mu.Unlock()
	for range attempts {
		if w.line, w.err = o.connect(o.servers[server], o.names[name]); w.err == nil || o.ctx.Err() != nil {
			break
		}
		o.logger.Debug("warp: server ", server, ", name ", name, ": ", w.err)
		server = (server + 1) % len(o.servers)
		if !errors.Is(w.err, errOther) { // somebody on the way may dislike the name
			name = (name + 1) % len(o.names)
		}
	}
	o.mu.Lock()
	o.opening, o.server, o.name = nil, server, name
	if w.err == nil {
		o.line = w.line
	}
	o.mu.Unlock()
	close(w.done)
}

// errOther: it is a machine of Cloudflare, but not one for WARP.
var errOther = errors.New("warp: another machine answered")

// line is one tunnel: the request, and a small network of our own in it.
type line struct {
	device wireguard.Device
	run    context.Context
	cancel context.CancelFunc
	h2     *http2.ClientConn
	tcp    net.Conn
	dead   chan struct{}

	mu    sync.Mutex
	users int
	conns map[*conn]struct{}
	idle  *time.Timer
	over  bool

	packets  chan []byte
	rest     []byte
	waiting  atomic.Int64 // since when (ms) a packet waits for any answer
	checking atomic.Bool
}

func (o *Outbound) connect(server M.Socksaddr, name tls.Config) (l *line, err error) {
	wait, stop := context.WithTimeout(o.ctx, openWait)
	defer stop()
	raw, err := o.dialer.DialContext(wait, N.NetworkTCP, server)
	if err != nil {
		return nil, err
	}
	secure, err := tls.ClientHandshake(wait, raw, name)
	if err != nil {
		raw.Close()
		if strings.Contains(err.Error(), "unrecognized remote public key") || strings.Contains(err.Error(), "handshake failure") {
			err = errOther
		}
		return nil, err
	}
	run, cancel := context.WithCancel(o.ctx)
	l = &line{run: run, cancel: cancel, conns: map[*conn]struct{}{}, tcp: secure, dead: make(chan struct{}), packets: make(chan []byte, queue)}
	late := context.AfterFunc(wait, func() { l.close(os.ErrDeadlineExceeded) })
	defer func() {
		if !late() && err == nil {
			err = os.ErrDeadlineExceeded
		}
		if err != nil {
			l.close(err)
			l = nil
		}
	}()
	if l.device, err = wireguard.NewDevice(wireguard.DeviceOptions{Context: run, Logger: o.logger, MTU: mtu, Address: o.address}); err != nil {
		return
	}
	if err = l.device.Start(); err != nil {
		return
	}
	if l.h2, err = (&http2.Transport{DisableCompression: true}).NewClientConn(secure); err != nil {
		return
	}
	r := (&http.Request{Method: http.MethodConnect, URL: &url.URL{Scheme: "https", Host: "cloudflareaccess.com:443"}, Host: "cloudflareaccess.com:443",
		Header: http.Header{"User-Agent": {""}, "Cf-Connect-Proto": {"cf-connect-ip"}, "Pq-Enabled": {"false"}}, Body: (*upload)(l), ContentLength: -1}).WithContext(run)
	go l.collect()
	w, err := l.h2.RoundTrip(r)
	if err != nil {
		return
	}
	if w.StatusCode/100 != 2 {
		w.Body.Close()
		err = E.New("warp: ", w.Status)
		return
	}
	go l.download(w.Body)
	return
}

func (l *line) join() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.over {
		return false
	}
	l.users++
	if l.idle != nil {
		l.idle.Stop()
		l.idle = nil
	}
	return true
}

func (l *line) keep(c *conn) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.conns[c] = struct{}{}
	return !l.over
}

func (l *line) give(c *conn) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.conns, c)
	if l.users--; l.users == 0 && !l.over {
		l.idle = time.AfterFunc(idleTime, func() {
			l.mu.Lock()
			unused := l.users == 0
			l.over = l.over || unused // nobody may join any more
			l.mu.Unlock()
			if unused {
				l.end()
			}
		})
	}
}

// close ends the line and everything that runs over it.
func (l *line) close(error) {
	l.mu.Lock()
	l.over = true
	l.mu.Unlock()
	l.end()
}

func (l *line) end() {
	l.mu.Lock()
	select {
	case <-l.dead:
		l.mu.Unlock()
		return
	default:
		close(l.dead)
	}
	if l.idle != nil {
		l.idle.Stop()
	}
	l.cancel()
	for c := range l.conns {
		c.Conn.SetDeadline(past)
	}
	l.mu.Unlock()
	l.tcp.Close()
	if l.device != nil {
		l.device.Close()
	}
}

// collect takes the packets of our small network.
func (l *line) collect() {
	bufs, sizes := [][]byte{make([]byte, mtu+64)}, []int{0}
	for {
		if _, err := l.device.Read(bufs, sizes, 0); err != nil {
			l.close(err)
			return
		}
		p := make([]byte, 0, sizes[0]+8)
		p = binary.AppendUvarint(p, 0) // a datagram
		p = appendVarint(p, uint64(sizes[0]))
		p = append(p, bufs[0][:sizes[0]]...)
		select {
		case l.packets <- p:
		case <-l.dead:
			return
		}
		if expects(bufs[0][:sizes[0]]) && l.waiting.CompareAndSwap(0, time.Now().UnixMilli()) {
			l.watch()
		}
	}
}

// expects: does this packet want an answer? The last "got it" of a download does not.
func expects(p []byte) bool {
	head, size := 40, len(p)
	if p[0]>>4 == 4 {
		head = int(p[0]&15) * 4
		size = int(binary.BigEndian.Uint16(p[2:]))
	}
	if len(p) < head+20 {
		return false
	}
	const finSyn = 3
	return p[head+13]&finSyn != 0 || size > head+int(p[head+12]>>4)*4
}

// watch looks later whether an answer came. While nothing is sent, nothing runs.
func (l *line) watch() {
	if l.checking.CompareAndSwap(false, true) {
		time.AfterFunc(deafTime, l.check)
	}
}

// check asks their server for a sign of life when nothing came back for a while.
func (l *line) check() {
	if since := l.waiting.Load(); since != 0 && l.run.Err() == nil {
		if left := deafTime - time.Duration(time.Now().UnixMilli()-since)*time.Millisecond; left > 0 {
			time.AfterFunc(left, l.check)
			return
		}
		ctx, cancel := context.WithTimeout(l.run, pingWait)
		err := l.h2.Ping(ctx)
		cancel()
		if err != nil {
			l.close(err)
			return
		}
		l.waiting.Store(0)
	}
	l.checking.Store(false)
	if l.waiting.Load() != 0 {
		l.watch()
	}
}

// upload is the body of the request: as many packets in one piece as there are.
type upload line

func (u *upload) Read(b []byte) (n int, err error) {
	if len(u.rest) == 0 {
		select {
		case u.rest = <-u.packets:
		case <-u.dead:
			return 0, io.EOF
		}
	}
	for {
		c := copy(b[n:], u.rest)
		n, u.rest = n+c, u.rest[c:]
		if len(u.rest) > 0 {
			return
		}
		select {
		case u.rest = <-u.packets:
		default:
			return
		}
	}
}

// Close is called by the library when the request is over, whoever ended it.
func (u *upload) Close() error {
	(*line)(u).close(io.EOF)
	return nil
}

func (l *line) download(body io.ReadCloser) {
	defer body.Close()
	r := bufio.NewReaderSize(body, 64<<10)
	packet := make([]byte, 64<<10)
	for {
		kind, err := readVarint(r)
		if err != nil {
			l.close(err)
			return
		}
		size, err := readVarint(r)
		if err != nil || size > uint64(len(packet)) {
			l.close(err)
			return
		}
		if _, err = io.ReadFull(r, packet[:size]); err != nil {
			l.close(err)
			return
		}
		l.waiting.Store(0)
		if kind != 0 || size < 20 || packet[0]>>4 != 4 && packet[0]>>4 != 6 {
			continue
		}
		l.device.Write([][]byte{packet[:size]}, 0)
	}
}

// The numbers of QUIC: the first two bits say how many bytes there are.

func appendVarint(b []byte, v uint64) []byte {
	switch {
	case v < 1<<6:
		return append(b, byte(v))
	case v < 1<<14:
		return binary.BigEndian.AppendUint16(b, uint16(v)|1<<14)
	default:
		return binary.BigEndian.AppendUint32(b, uint32(v)|1<<31)
	}
}

func readVarint(r *bufio.Reader) (uint64, error) {
	b, err := r.ReadByte()
	if err != nil {
		return 0, err
	}
	v := uint64(b & 0x3f)
	for range 1<<(b>>6) - 1 {
		if b, err = r.ReadByte(); err != nil {
			return 0, err
		}
		v = v<<8 | uint64(b)
	}
	return v, nil
}
