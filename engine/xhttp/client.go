// Package xhttp carries a tunnel in ordinary web requests, for a second way through a CDN: one download that does not end,
// and an upload cut into many small posts. It speaks the "packet-up" mode of Xray's XHTTP, so a server may be Xray or ours.
//
// The outbound is only the cable: another outbound (vless) names it as its "detour" and speaks its protocol inside.
package xhttp

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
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
	E "github.com/sagernet/sing/common/exceptions"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"

	"golang.org/x/net/http2"
)

const Type = "xhttp"

type Options struct {
	option.DialerOptions
	option.ServerOptions
	option.OutboundTLSOptionsContainer
	Host string `json:"host,omitempty"` // name of the website, if it is not the address
	URI  string `json:"uri,omitempty"`  // the secret folder on it
}

const (
	postMax     = 256 << 10             // bytes of one post
	postGap     = 25 * time.Millisecond // between two posts, so that small writes travel together
	postsFlying = 8                     // posts that may be unanswered
	perConn     = 8                     // tunnels in one connection; more would wait for each other's lost packets
	connLife    = 5 * time.Minute       // then new tunnels get a new connection
	answerWait  = 12 * time.Second      // for the first bytes of the download
	agent       = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36"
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
	dial func(ctx context.Context) (net.Conn, error)
	h2   bool
	base url.URL
	host string

	mu    sync.Mutex
	lines []*line
	tls   tls.Config
}

// line is one connection to the CDN with several tunnels in it.
type line struct {
	trip   http.RoundTripper
	born   time.Time
	users  int
	closed bool // gets no new tunnels
}

func New(ctx context.Context, router adapter.Router, logger log.ContextLogger, tag string, options Options) (adapter.Outbound, error) {
	d, err := dialer.New(ctx, options.DialerOptions, options.ServerIsDomain())
	if err != nil {
		return nil, err
	}
	server := options.ServerOptions.Build()
	o := &Outbound{Adapter: outbound.NewAdapterWithDialerOptions(Type, tag, []string{N.NetworkTCP}, options.DialerOptions), host: options.Host}
	o.dial = func(ctx context.Context) (net.Conn, error) { return d.DialContext(ctx, N.NetworkTCP, server) }
	o.base = url.URL{Scheme: "http", Host: server.String(), Path: "/" + strings.Trim(options.URI, "/")}
	if options.TLS != nil && options.TLS.Enabled {
		config, err := tls.NewClientWithOptions(tls.ClientOptions{Context: ctx, Logger: logger, ServerAddress: options.Server, Options: *options.TLS})
		if err != nil {
			return nil, err
		}
		config.SetNextProtos([]string{http2.NextProtoTLS})
		o.tls = config
		o.dial = func(ctx context.Context) (net.Conn, error) { return o.secure(ctx, d, server) }
		o.h2, o.base.Scheme = true, "https"
		if o.host == "" {
			o.host = options.TLS.ServerName
		}
	}
	if o.host == "" {
		o.host = options.Server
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

// reset: the network has changed, the old connections lead nowhere.
func (o *Outbound) reset() {
	o.mu.Lock()
	lines := o.lines
	o.lines = nil
	for _, l := range lines {
		l.closed = true
	}
	o.mu.Unlock()
	for _, l := range lines {
		l.idle()
	}
}

func (l *line) idle() {
	if c, ok := l.trip.(interface{ CloseIdleConnections() }); ok {
		c.CloseIdleConnections()
	}
}

func (o *Outbound) take() *line {
	o.mu.Lock()
	defer o.mu.Unlock()
	var best *line
	keep := o.lines[:0]
	for _, l := range o.lines {
		if l.closed || time.Since(l.born) > connLife {
			l.closed = true
			if l.users == 0 {
				go l.idle()
			}
			continue
		}
		keep = append(keep, l)
		if l.users < perConn && (best == nil || l.users > best.users) {
			best = l
		}
	}
	o.lines = keep
	if best == nil {
		best = &line{born: time.Now()}
		if o.h2 {
			best.trip = &http2.Transport{
				ReadIdleTimeout: 20 * time.Second, PingTimeout: 10 * time.Second, DisableCompression: true,
				DialTLSContext: func(ctx context.Context, _, _ string, _ *tls.STDConfig) (net.Conn, error) { return o.dial(ctx) },
			}
		} else {
			best.trip = &http.Transport{
				DisableCompression: true, IdleConnTimeout: time.Minute, MaxIdleConnsPerHost: postsFlying,
				DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return o.dial(ctx) },
			}
		}
		o.lines = append(o.lines, best)
	}
	best.users++
	return best
}

func (o *Outbound) give(l *line, broken bool) {
	o.mu.Lock()
	l.users--
	l.closed = l.closed || broken
	last := l.closed && l.users == 0
	o.mu.Unlock()
	if last {
		l.idle()
	}
}

func (o *Outbound) request(ctx context.Context, method, path string, body []byte) *http.Request {
	u := o.base
	u.Path += path
	r := (&http.Request{Method: method, URL: &u, Host: o.host, Header: http.Header{}}).WithContext(ctx)
	r.Header.Set("User-Agent", agent)
	r.Header.Set("Referer", "https://"+o.host+o.base.Path+"?x_padding="+strings.Repeat("X", 100+random(800))) // hides the length
	if body != nil {
		r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
		r.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(body)), nil }
	}
	return r
}

func random(n int64) int {
	v, _ := rand.Int(rand.Reader, big.NewInt(n))
	return int(v.Int64())
}

func session() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	h := hex.EncodeToString(b)
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// DialContext opens a tunnel to the server of this outbound. Where it goes from there is said inside of it.
func (o *Outbound) DialContext(ctx context.Context, network string, destination M.Socksaddr) (net.Conn, error) {
	if N.NetworkName(network) != N.NetworkTCP {
		return nil, E.Extend(N.ErrUnknownNetwork, network)
	}
	run, cancel := context.WithCancel(context.WithoutCancel(ctx))
	c := &conn{o: o, line: o.take(), run: run, cancel: cancel, path: "/" + session(), ready: make(chan struct{}), wake: make(chan struct{}, 1), flying: make(chan struct{}, postsFlying)}
	c.room = sync.NewCond(&c.mu)
	go c.download()
	go c.upload()
	return c, nil
}

func (o *Outbound) ListenPacket(ctx context.Context, destination M.Socksaddr) (net.PacketConn, error) {
	return nil, os.ErrInvalid
}

type conn struct {
	o      *Outbound
	line   *line
	run    context.Context
	cancel context.CancelFunc
	path   string

	ready chan struct{} // closed when body or err is known
	body  io.ReadCloser
	err   error

	mu      sync.Mutex
	room    *sync.Cond
	pending []byte
	dead    error
	wake    chan struct{}
	flying  chan struct{}
	once    sync.Once
	broken  atomic.Bool
}

func (c *conn) download() {
	defer close(c.ready)
	late := time.AfterFunc(answerWait, func() { c.broken.Store(true); c.cancel() })
	r, err := c.line.trip.RoundTrip(c.o.request(c.run, http.MethodGet, c.path, nil))
	if !late.Stop() && err == nil {
		err = os.ErrDeadlineExceeded
		r.Body.Close()
	}
	if err == nil && r.StatusCode != http.StatusOK {
		r.Body.Close()
		err = E.New("xhttp: ", r.Status)
	}
	if err != nil {
		if c.run.Err() == nil || c.broken.Load() {
			c.broken.Store(true)
		}
		c.err = err
		go c.stop(err)
		return
	}
	c.body = r.Body
}

func (c *conn) upload() {
	for seq := 0; ; seq++ {
		var piece []byte
		for {
			c.mu.Lock()
			if n := min(len(c.pending), postMax); n > 0 {
				piece = c.pending[:n:n]
				c.pending = c.pending[n:]
				c.room.Broadcast()
			}
			c.mu.Unlock()
			if piece != nil {
				break
			}
			select {
			case <-c.wake:
			case <-c.run.Done():
				return
			}
		}
		select {
		case c.flying <- struct{}{}:
		case <-c.run.Done():
			return
		}
		go func() {
			err := c.post(seq, piece)
			<-c.flying
			if err != nil && c.run.Err() == nil {
				c.broken.Store(true)
				c.stop(err)
			}
		}()
		select {
		case <-time.After(postGap):
		case <-c.run.Done():
			return
		}
	}
}

func (c *conn) post(seq int, piece []byte) error {
	r, err := c.line.trip.RoundTrip(c.o.request(c.run, http.MethodPost, c.path+"/"+strconv.Itoa(seq), piece))
	if err != nil {
		return err
	}
	io.Copy(io.Discard, io.LimitReader(r.Body, 4096))
	r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return E.New("xhttp: ", r.Status)
	}
	return nil
}

func (c *conn) Read(p []byte) (int, error) {
	<-c.ready
	if c.err != nil {
		return 0, c.err
	}
	n, err := c.body.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		c.mu.Lock()
		if c.dead != nil {
			err = c.dead
		}
		c.mu.Unlock()
	}
	return n, err
}

func (c *conn) Write(p []byte) (int, error) {
	for sent := 0; sent < len(p); {
		c.mu.Lock()
		for len(c.pending) >= 2*postMax && c.dead == nil {
			c.room.Wait()
		}
		if c.dead != nil {
			c.mu.Unlock()
			return sent, c.dead
		}
		n := min(len(p)-sent, 2*postMax-len(c.pending))
		c.pending = append(c.pending, p[sent:sent+n]...)
		sent += n
		c.mu.Unlock()
		select {
		case c.wake <- struct{}{}:
		default:
		}
	}
	return len(p), nil
}

func (c *conn) stop(why error) {
	c.once.Do(func() {
		c.mu.Lock()
		c.dead = why
		c.room.Broadcast()
		c.mu.Unlock()
		c.cancel()
		<-c.ready
		if c.body != nil {
			c.body.Close()
		}
		c.o.give(c.line, c.broken.Load())
	})
}

// Close lets what was written just before go out: the last words of a connection often come together with its end.
func (c *conn) Close() error {
	go func() {
		for end := time.Now().Add(3 * time.Second); time.Now().Before(end) && c.run.Err() == nil; time.Sleep(20 * time.Millisecond) {
			c.mu.Lock()
			left := len(c.pending)
			c.mu.Unlock()
			if left == 0 && len(c.flying) == 0 {
				break
			}
		}
		c.stop(net.ErrClosed)
	}()
	c.mu.Lock()
	if c.dead == nil {
		c.dead = net.ErrClosed
	}
	c.room.Broadcast()
	c.mu.Unlock()
	select {
	case <-c.ready:
		if c.body != nil {
			c.body.Close()
		}
	default:
	}
	return nil
}

func (c *conn) LocalAddr() net.Addr                { return M.Socksaddr{} }
func (c *conn) RemoteAddr() net.Addr               { return M.Socksaddr{} }
func (c *conn) SetDeadline(t time.Time) error      { return os.ErrInvalid }
func (c *conn) SetReadDeadline(t time.Time) error  { return os.ErrInvalid }
func (c *conn) SetWriteDeadline(t time.Time) error { return os.ErrInvalid }
func (c *conn) NeedAdditionalReadDeadline() bool   { return true }
