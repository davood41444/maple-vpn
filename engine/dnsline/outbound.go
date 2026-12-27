// Package dnsline is the way for a day when nothing else is open: a tunnel in the questions that every device asks the DNS
// servers of its provider, and in their answers. It speaks the protocol of dnstt (www.bamsoftware.com/software/dnstt),
// which is encrypted up to our server, and spreads the questions over several DNS servers. It is slow: for text messages.
//
// The outbound is only the cable: another outbound names it as its "detour" and speaks its protocol inside.
package dnsline

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/common/dialer"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	E "github.com/sagernet/sing/common/exceptions"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
	"github.com/sagernet/sing/service"
	"github.com/sagernet/smux"

	"github.com/xtaci/kcp-go/v5"
	"www.bamsoftware.com/git/dnstt.git/dns"
	"www.bamsoftware.com/git/dnstt.git/noise"
	"www.bamsoftware.com/git/dnstt.git/turbotunnel"
)

const (
	Type      = "dnsline"
	serverMax = 6                // DNS servers used at a time
	shortName = 170              // some DNS servers refuse longer names
	testTime  = 4 * time.Second  // for an answer to a test
	joinTime  = 30 * time.Second // to get through to our server
	lookTime  = 3 * time.Second  // so long without an answer: look for other DNS servers
	deadTime  = 30 * time.Second // so long without an answer: start again
	window    = 24               // packets that the server may send without hearing from us
	dialTime  = 40 * time.Second // a new connection waits so long for the way to open
)

type Options struct {
	option.DialerOptions
	Domain    string   `json:"domain"`              // questions for names under it reach our server
	Key       string   `json:"key"`                 // public key of our server, hexadecimal
	Resolvers []string `json:"resolvers,omitempty"` // DNS servers to try besides those of the network: address or address:port
}

func RegisterOutbound(registry *outbound.Registry) {
	outbound.Register[Options](registry, Type, New)
}

var (
	_       adapter.Outbound                = (*Outbound)(nil)
	_       adapter.InterfaceUpdateListener = (*Outbound)(nil)
	current atomic.Pointer[Outbound]
)

// Notify, when set, is called after the state changed.
var Notify atomic.Pointer[func()]

// Current is the running instance, nil when this way is not in use.
func Current() *Outbound { return current.Load() }

type event struct {
	Time int64  `json:"t"`
	Kind string `json:"k"` // up, down
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
}

type Outbound struct {
	outbound.Adapter
	logger  log.ContextLogger
	dialer  N.Dialer
	network adapter.NetworkManager
	domain  dns.Name
	key     []byte
	others  []M.Socksaddr

	rx, tx atomic.Int64

	mu      sync.Mutex
	session *smux.Session
	stop    context.CancelFunc // of the session
	ready   chan struct{}      // closed as long as there is a session
	since   time.Time
	ping    time.Duration
	servers int
	was     bool // there has been a session
	conns   int
	events  []event
	again   chan struct{} // look for DNS servers now
}

func New(ctx context.Context, router adapter.Router, logger log.ContextLogger, tag string, options Options) (adapter.Outbound, error) {
	d, err := dialer.New(ctx, options.DialerOptions, false)
	if err != nil {
		return nil, err
	}
	o := &Outbound{Adapter: outbound.NewAdapterWithDialerOptions(Type, tag, []string{N.NetworkTCP}, options.DialerOptions),
		logger: logger, dialer: d, network: service.FromContext[adapter.NetworkManager](ctx),
		ready: make(chan struct{}), again: make(chan struct{}, 1)}
	if o.domain, err = dns.ParseName(strings.ToLower(options.Domain)); err != nil || len(o.domain) == 0 {
		return nil, E.New("bad domain")
	}
	if capacity(o.domain, shortName) < 60 {
		return nil, E.New("the domain is too long")
	}
	if o.key, err = noise.DecodeKey(options.Key); err != nil {
		return nil, E.New("bad key")
	}
	for _, s := range options.Resolvers {
		if a, ok := address(s); ok {
			o.others = append(o.others, a)
		}
	}
	return o, nil
}

// address reads "1.2.3.4" or "1.2.3.4:53".
func address(s string) (M.Socksaddr, bool) {
	if a, err := netip.ParseAddr(s); err == nil {
		return M.SocksaddrFrom(a.WithZone(""), 53), true
	}
	a, err := netip.ParseAddrPort(s)
	return M.SocksaddrFromNetIP(a), err == nil
}

func (o *Outbound) Start(stage adapter.StartStage, scope *adapter.Scope) error {
	if stage != adapter.StartStateStarted {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	current.Store(o)
	scope.Add(func() error {
		cancel()
		current.CompareAndSwap(o, nil)
		return nil
	})
	go o.run(ctx)
	return nil
}

// InterfaceUpdated: another network has other DNS servers.
func (o *Outbound) InterfaceUpdated(context.Context) { o.Recheck() }

// Recheck looks for the best DNS servers again.
func (o *Outbound) Recheck() {
	o.mu.Lock()
	stop := o.stop
	o.mu.Unlock()
	if stop != nil {
		stop()
	}
	select {
	case o.again <- struct{}{}:
	default:
	}
}

func (o *Outbound) run(ctx context.Context) {
	pause := time.Second
	for ctx.Err() == nil {
		begin := time.Now()
		if err := o.live(ctx); err != nil {
			o.logger.Warn("no way through DNS: ", err)
		}
		if time.Since(begin) > time.Minute {
			pause = time.Second
		}
		select {
		case <-ctx.Done():
		case <-o.again:
			pause = time.Second
		case <-time.After(pause):
			pause = min(pause*2, 20*time.Second)
		}
	}
}

// live finds DNS servers, opens a session through them and stays until it is dead.
func (o *Outbound) live(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	o.mu.Lock()
	o.stop = cancel
	o.mu.Unlock()
	servers, size := o.search(ctx)
	if len(servers) == 0 {
		return errors.New("no DNS server passes our questions on")
	}
	o.logger.Info("DNS servers: ", len(servers), ", name length: ", size)
	l := newLine(ctx, o.domain, servers)
	conn, err := kcp.NewConn2(turbotunnel.DummyAddr{}, nil, 0, 0, l)
	if err != nil {
		return err
	}
	defer conn.Close()
	conn.SetStreamMode(true)
	conn.SetNoDelay(1, 0, 2, 1)                         // repeats lost packets sooner than dnstt does
	conn.SetWindowSize(turbotunnel.QueueSize/2, window) // little may wait on the way, or a message stays behind a picture
	if !conn.SetMtu(capacity(o.domain, size)) {
		return errors.New("bad packet size")
	}
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	conn.SetDeadline(time.Now().Add(joinTime))
	begin := time.Now()
	secret, err := noise.NewClient(conn, o.key)
	if err != nil {
		return E.Cause(err, "our server does not answer")
	}
	took := time.Since(begin)
	conn.SetDeadline(time.Time{})
	config := smux.DefaultConfig()
	config.Version = 2
	config.KeepAliveInterval = 25 * time.Second
	config.KeepAliveTimeout = 2 * time.Minute
	config.MaxStreamBuffer = 1 << 20
	session, err := smux.Client(secret, config)
	if err != nil {
		return err
	}
	defer session.Close()
	o.open(session, took, len(servers))
	defer o.lost()
	look := time.Now().Add(4 * time.Second) // once more for those that have lost the first test
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-session.CloseChan():
			return errors.New("the session has ended")
		case <-time.After(time.Second):
		}
		silence := l.silence()
		if silence > deadTime {
			return errors.New("the DNS servers have stopped answering")
		}
		if silence > lookTime || !look.IsZero() && time.Now().After(look) {
			look = time.Time{}
			more := o.test(ctx, o.list(l.known()), size)
			l.add(more)
			o.logger.Info("more DNS servers: ", len(more))
		}
	}
}

func (o *Outbound) open(session *smux.Session, ping time.Duration, servers int) {
	o.mu.Lock()
	o.session, o.since, o.ping, o.servers, o.was = session, time.Now(), ping, servers, true
	o.events = append(o.events, event{Time: time.Now().Unix(), Kind: "up", To: Name})
	close(o.ready)
	o.mu.Unlock()
	changed()
}

func (o *Outbound) lost() {
	o.mu.Lock()
	o.session, o.ready = nil, make(chan struct{})
	o.events = append(o.events, event{Time: time.Now().Unix(), Kind: "down", From: Name})
	if len(o.events) > 40 {
		o.events = o.events[len(o.events)-40:]
	}
	o.mu.Unlock()
	changed()
}

func changed() {
	if f := Notify.Load(); f != nil {
		go (*f)()
	}
}

// list: all DNS servers we know, but not those in without.
func (o *Outbound) list(without map[M.Socksaddr]bool) (list []M.Socksaddr) {
	seen := map[M.Socksaddr]bool{}
	for _, a := range append(o.own(), o.others...) {
		if !seen[a] && !without[a] {
			seen[a] = true
			list = append(list, a)
		}
	}
	return
}

// search tests all known DNS servers at once and returns the quickest that lead to our server, and the length of the
// names they accept.
func (o *Outbound) search(ctx context.Context) ([]*resolver, int) {
	list := o.list(nil)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	long, short := make(chan []*resolver, 1), make(chan []*resolver, 1)
	go func() { long <- o.test(ctx, list, nameMax) }()
	select {
	case found := <-long:
		if len(found) > 0 {
			return found, nameMax
		}
		return o.test(ctx, list, shortName), shortName
	case <-time.After(1300 * time.Millisecond):
	}
	go func() { short <- o.test(ctx, list, shortName) }()
	for range 2 {
		select {
		case found := <-long:
			if len(found) > 0 {
				go discard(short)
				return found, nameMax
			}
		case found := <-short:
			if len(found) > 0 {
				go discard(long)
				return found, shortName
			}
		}
	}
	return nil, 0
}

func discard(results <-chan []*resolver) {
	for _, r := range <-results {
		r.conn.Close()
	}
}

// test returns those of the list that pass names of the given length on, the quickest first.
func (o *Outbound) test(ctx context.Context, list []M.Socksaddr, size int) (found []*resolver) {
	ctx, cancel := context.WithTimeout(ctx, testTime)
	defer cancel()
	results := make(chan *resolver, len(list))
	for _, a := range list {
		go func() {
			r, err := try(ctx, o.dialer, a, o.domain, size)
			if err != nil {
				r = nil
			}
			results <- r
		}()
	}
	var enough <-chan time.Time // when some have answered, the others get a little more time
	for left := len(list); left > 0; {
		select {
		case r := <-results:
			left--
			if r == nil {
				continue
			}
			found = append(found, r)
			if enough == nil {
				enough = time.After(1500 * time.Millisecond)
			}
		case <-enough:
			cancel()
			enough = nil
			for ; left > 0; left-- {
				if r := <-results; r != nil {
					found = append(found, r)
				}
			}
		}
	}
	sort.Slice(found, func(i, j int) bool { return found[i].took < found[j].took })
	for len(found) > serverMax {
		found[len(found)-1].conn.Close()
		found = found[:len(found)-1]
	}
	return found
}

// own: the DNS servers of the network the device is using.
func (o *Outbound) own() (list []M.Socksaddr) {
	names := systemServers()
	if o.network != nil {
		if i := o.network.DefaultNetworkInterface(); i != nil {
			names = append(append([]string{}, i.DNSServers...), names...)
		}
	}
	for _, s := range names {
		if a, ok := address(s); ok && a.Addr.Is4() {
			list = append(list, a)
		}
	}
	return
}

func (o *Outbound) DialContext(ctx context.Context, network string, destination M.Socksaddr) (net.Conn, error) {
	if N.NetworkName(network) != N.NetworkTCP {
		return nil, errors.New("only TCP")
	}
	timer := time.NewTimer(dialTime)
	defer timer.Stop()
	for {
		o.mu.Lock()
		session, ready := o.session, o.ready
		o.mu.Unlock()
		if session != nil {
			stream, err := session.OpenStream()
			if err != nil {
				return nil, err
			}
			o.mu.Lock()
			o.conns++
			o.mu.Unlock()
			return &counted{Conn: stream, o: o}, nil
		}
		select {
		case <-ready:
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
			return nil, errors.New("no way through DNS yet")
		}
	}
}

func (o *Outbound) ListenPacket(context.Context, M.Socksaddr) (net.PacketConn, error) {
	return nil, errors.New("only TCP")
}

type counted struct {
	net.Conn
	o    *Outbound
	once sync.Once
}

func (c *counted) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.o.rx.Add(int64(n))
	return n, err
}

// Write keeps a copy of p: the multiplexer may still be waiting for its turn with p when the connection is closed, and the
// caller uses p again.
func (c *counted) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(bytes.Clone(p))
	c.o.tx.Add(int64(n))
	return n, err
}

// The router gives the first piece of a connection 300 ms. That is not enough here, and a piece cannot be taken back: it
// would arrive although it counts as not sent. A dead session ends all writing.
func (c *counted) SetWriteDeadline(time.Time) error { return nil }
func (c *counted) SetDeadline(t time.Time) error    { return c.Conn.SetReadDeadline(t) }

func (c *counted) Close() error {
	c.once.Do(func() {
		c.o.mu.Lock()
		c.o.conns--
		c.o.mu.Unlock()
	})
	return c.Conn.Close()
}

// Name is the name of this path in the user interfaces.
const Name = "dns"

// StatusJSON has the same form as the one of package smart, and "text": true.
func (o *Outbound) StatusJSON(events bool) string {
	net := "net"
	if o.network != nil {
		if m := o.network.InterfaceMonitor(); m != nil && m.DefaultInterface() == nil {
			net = "none"
		} else if i := o.network.DefaultNetworkInterface(); i != nil {
			net = i.Type.String()
		}
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	on := o.session != nil
	s := map[string]any{"text": true, "state": "starting", "down": o.rx.Load(), "up": o.tx.Load(), "conns": o.conns, "net": net,
		"paths": []any{map[string]any{"tag": Name, "site": "de", "alive": on, "active": on, "ping": o.ping.Milliseconds(), "down": o.rx.Load(), "up": o.tx.Load()}}}
	if on {
		s["state"], s["path"], s["site"], s["ping"], s["since"], s["servers"] = "on", Name, "de", o.ping.Milliseconds(), o.since.Unix(), o.servers
	} else if o.was {
		s["state"] = "searching"
	}
	if events {
		s["events"] = o.events
	}
	b, _ := json.Marshal(s)
	return string(b)
}
