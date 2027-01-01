package home

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/inbound"
	"github.com/sagernet/sing-box/common/dialer"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	E "github.com/sagernet/sing/common/exceptions"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
	"github.com/sagernet/sing/service"

	"github.com/sagernet/quic-go"
	"golang.org/x/time/rate"
)

type BridgeOptions struct {
	option.DialerOptions
	URI     string `json:"uri"` // where phones and bridges meet
	Key     string `json:"key"`
	Version string `json:"version"`
	Port    int    `json:"port"` // UDP, always the same one: see port.go
	Limits
}

// Limits are the wishes of the people at whose home the bridge is.
type Limits struct {
	Speed int64 `json:"speed,omitempty"` // bytes per second in each direction, 0 = as fast as it goes
	Full  bool  `json:"full,omitempty"`  // nobody may come in now
	Open  bool  `json:"open,omitempty"`  // ask the router to open the port
}

const (
	pollWait  = 60 * time.Second // the panel answers after half of it at the latest
	doorWait  = 8 * time.Second
	maxPhones = 24
)

func RegisterInbound(registry *inbound.Registry) {
	inbound.Register[BridgeOptions](registry, Type, NewBridge)
}

// Status is what the window of the bridge shows.
type Status struct {
	State  string   `json:"state"`  // "waiting" for phones, "offline", "refused" by the panel
	Phones int      `json:"phones"` // that are connected now
	Up     int64    `json:"up"`     // bytes since the start, from the phones to our servers
	Down   int64    `json:"down"`
	Name   string   `json:"name,omitempty"` // of this bridge in the panel
	Doors  []string `json:"doors,omitempty"`

	Port    int    `json:"port"`
	Looked  bool   `json:"looked"`           // it is known whether the port is open
	Reached bool   `json:"reached"`          // it is: also phones in strict networks come through
	Router  string `json:"router,omitempty"` // what the router said: "open", "refused", "none" = there is none that can be asked
}

// Bridge waits for phones and brings their connections to the doors of our servers, and nowhere else.
type Bridge struct {
	inbound.Adapter
	ctx     context.Context
	cancel  context.CancelFunc
	logger  log.ContextLogger
	dialer  N.Dialer
	dns     adapter.DNSRouter
	options BridgeOptions
	client  *http.Client

	up, down atomic.Int64
	speed    [2]*rate.Limiter
	phones   atomic.Int32

	mu     sync.Mutex
	socket *socket
	limits Limits
	state  string
	name   string
	doors  map[string]bool
	lines  map[*quic.Conn]struct{}
	wake   context.CancelFunc // ends the question that waits at the panel

	routerSaid      string
	at              netip.AddrPort // the port as it is outside
	reached, looked bool
	portWake        chan struct{}
	portDone        chan struct{}
	started         bool
	router          *router // only keepPort uses it
}

var current atomic.Pointer[Bridge]

// Current is the bridge that runs in this program, or nil.
func Current() *Bridge { return current.Load() }

func NewBridge(ctx context.Context, router adapter.Router, logger log.ContextLogger, tag string, options BridgeOptions) (adapter.Inbound, error) {
	d, err := dialer.New(ctx, options.DialerOptions, false)
	if err != nil {
		return nil, err
	}
	if options.URI == "" || options.Key == "" {
		return nil, E.New("home: a bridge needs a meeting point and a key")
	}
	b := &Bridge{Adapter: inbound.NewAdapter(Type, tag), logger: logger, dialer: d, dns: service.FromContext[adapter.DNSRouter](ctx), options: options, state: "offline",
		lines: map[*quic.Conn]struct{}{}, portWake: make(chan struct{}, 1), portDone: make(chan struct{}), speed: [2]*rate.Limiter{rate.NewLimiter(rate.Inf, 256<<10), rate.NewLimiter(rate.Inf, 256<<10)}}
	b.ctx, b.cancel = context.WithCancel(ctx)
	b.client = &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		to := M.ParseSocksaddr(address)
		if !to.IsIP() {
			a, err := lookup(ctx, b.dns, to.Fqdn)
			if err != nil {
				return nil, err
			}
			to = M.SocksaddrFrom(a, to.Port)
		}
		return d.DialContext(ctx, network, to)
	}, TLSHandshakeTimeout: 10 * time.Second, IdleConnTimeout: 2 * time.Minute, ForceAttemptHTTP2: true}}
	b.SetLimits(options.Limits)
	select {
	case <-b.portWake: // keepPort looks anyway when it starts
	default:
	}
	return b, nil
}

func (b *Bridge) Start(stage adapter.StartStage, scope *adapter.Scope) error {
	if stage == adapter.StartStateStarted {
		current.Store(b)
		go b.work()
		if b.options.Port != 0 {
			go b.keepPort()
		} else {
			close(b.portDone)
		}
		b.started = true
	}
	return nil
}

func (b *Bridge) Close() error {
	current.CompareAndSwap(b, nil)
	b.cancel()
	if b.started {
		<-b.portDone // the port in the router is closed again
	}
	b.hangUp()
	b.mu.Lock()
	s := b.socket
	b.socket = nil
	b.mu.Unlock()
	if s != nil {
		time.Sleep(50 * time.Millisecond) // the phones hear that it ends
		s.close()
	}
	return nil
}

func (b *Bridge) InterfaceUpdated(context.Context) {
	b.mu.Lock()
	s, wake := b.socket, b.wake
	b.socket = nil
	b.mu.Unlock()
	if s != nil {
		s.close()
	}
	if wake != nil {
		wake()
	}
	b.wakePort()
}

func (b *Bridge) Status() Status {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := Status{State: b.state, Phones: int(b.phones.Load()), Up: b.up.Load(), Down: b.down.Load(), Name: b.name, Port: b.options.Port, Looked: b.looked, Reached: b.reached, Router: b.routerSaid}
	for d := range b.doors {
		s.Doors = append(s.Doors, d)
	}
	return s
}

// SetLimits counts at once, also for connections that are open.
func (b *Bridge) SetLimits(l Limits) {
	b.mu.Lock()
	if b.limits.Open != l.Open {
		b.looked, b.reached, b.routerSaid = false, false, ""
		b.wakePort()
	}
	b.limits = l
	wake := b.wake
	b.mu.Unlock()
	for _, s := range b.speed {
		if l.Speed > 0 {
			s.SetLimit(rate.Limit(l.Speed))
		} else {
			s.SetLimit(rate.Inf)
		}
	}
	if l.Full {
		b.hangUp()
	}
	if wake != nil {
		wake()
	}
}

func (b *Bridge) hangUp() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for c := range b.lines {
		c.CloseWithError(0, "")
	}
}

// work asks the panel again and again whether a phone wants to come in. The panel keeps the question until there is one.
func (b *Bridge) work() {
	pause := time.Second
	for b.ctx.Err() == nil {
		var answer struct {
			Name   string   `json:"name"`
			Doors  []string `json:"doors"`
			Phones []struct {
				ID string `json:"id"`
				Side
			} `json:"phones"`
		}
		ctx, wake := context.WithCancel(b.ctx)
		b.mu.Lock()
		b.wake = wake
		question := map[string]any{"version": b.options.Version, "phones": b.phones.Load(), "up": b.up.Load(), "down": b.down.Load(), "full": b.limits.Full || b.phones.Load() >= maxPhones, "hello": b.state != "waiting", "open": b.reached}
		b.mu.Unlock()
		err := b.post(ctx, "", question, &answer)
		woken := ctx.Err() != nil
		wake()
		if b.ctx.Err() != nil {
			return
		}
		if woken {
			continue
		}
		state := "waiting"
		if err != nil {
			state = "offline"
			if errors.Is(err, errRefused) {
				state, pause = "refused", 30*time.Second
			}
			b.logger.Debug("home: ", err)
		}
		b.mu.Lock()
		b.state = state
		if err == nil {
			b.name, b.doors = answer.Name, map[string]bool{}
			for _, d := range answer.Doors {
				if public(d) {
					b.doors[d] = true
				}
			}
		}
		b.mu.Unlock()
		if err != nil {
			select {
			case <-time.After(pause):
			case <-b.ctx.Done():
			}
			pause = min(pause*2, 15*time.Second)
			continue
		}
		pause = time.Second
		for _, p := range answer.Phones {
			if b.phones.Load() < maxPhones {
				go b.meet(p.ID, p.Side)
			}
		}
	}
}

// public: whatever the panel says, a bridge never opens the way into the network of the home where it stands.
func public(door string) bool {
	a, err := netip.ParseAddrPort(door)
	return err == nil && a.Addr().Is4() && a.Addr().IsGlobalUnicast() && !a.Addr().IsPrivate() && !netip.MustParsePrefix("100.64.0.0/10").Contains(a.Addr()) || allowed(door)
}

var allowed = func(string) bool { return false } // tests have their doors on the same computer

var errRefused = errors.New("the panel does not know this bridge")

func (b *Bridge) post(ctx context.Context, what string, question, answer any) error {
	body, err := json.Marshal(question)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, pollWait)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, b.options.URI+what, bytes.NewReader(body))
	if err != nil {
		return err
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+b.options.Key)
	r.Header.Set("User-Agent", "MapleBridge/"+b.options.Version)
	w, err := b.client.Do(r)
	if err != nil {
		return err
	}
	defer w.Body.Close()
	switch w.StatusCode {
	case http.StatusOK:
		if answer == nil {
			return nil
		}
		return json.NewDecoder(io.LimitReader(w.Body, 256<<10)).Decode(answer)
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
		return errRefused
	}
	return E.New("the panel says ", w.Status)
}

func (b *Bridge) gate() (*socket, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.socket != nil && !b.socket.mux.IsClosed() {
		return b.socket, nil
	}
	s, err := open(b.ctx, b.dialer, b.listen())
	if err == nil {
		b.socket = s
	}
	return s, err
}

// meet makes the line with one phone and serves it until it ends.
func (b *Bridge) meet(id string, they Side) {
	s, err := b.gate()
	if err != nil {
		b.logger.Error("home: no socket: ", err)
		return
	}
	ways := s.ways(b.ctx, b.resolve)
	b.mu.Lock()
	if at := b.at.String(); b.reached && !slices.Contains(ways, at) {
		ways = append(ways, at)
	}
	b.mu.Unlock()
	p, err := s.party(ways)
	if err != nil {
		b.logger.Error("home: ", err)
		return
	}
	if err = b.post(b.ctx, "/answer", map[string]any{"id": id, "side": p.Side}, nil); err != nil {
		p.agent.Close()
		b.logger.Debug("home: ", err)
		return
	}
	c, err := p.call(b.ctx, they, true)
	if err != nil {
		b.logger.Debug("home: a phone did not come through: ", err)
		return
	}
	b.mu.Lock()
	full := b.limits.Full
	b.lines[c] = struct{}{}
	b.mu.Unlock()
	b.phones.Add(1)
	defer func() {
		b.phones.Add(-1)
		b.mu.Lock()
		delete(b.lines, c)
		b.mu.Unlock()
		c.CloseWithError(0, "")
	}()
	if full || b.ctx.Err() != nil {
		return
	}
	b.logger.Info("home: a phone is here")
	for {
		s, err := c.AcceptStream(b.ctx)
		if err != nil {
			b.logger.Info("home: a phone has gone")
			return
		}
		go b.carry(s)
	}
}

func (b *Bridge) carry(s *quic.Stream) {
	defer s.CancelRead(0)
	s.SetReadDeadline(time.Now().Add(doorWait))
	door, err := readDoor(s)
	b.mu.Lock()
	known := b.doors[door]
	b.mu.Unlock()
	if err != nil || !known {
		s.CancelWrite(1)
		return
	}
	s.SetReadDeadline(time.Time{})
	ctx, cancel := context.WithTimeout(b.ctx, doorWait)
	to, err := b.dialer.DialContext(ctx, N.NetworkTCP, M.ParseSocksaddr(door))
	cancel()
	if err != nil {
		s.CancelWrite(2)
		return
	}
	defer to.Close()
	defer context.AfterFunc(s.Context(), func() { to.Close() })() // the phone wants nothing more
	go func() {
		err := b.copy(to, s, 0)
		if c, ok := to.(N.WriteCloser); ok && err == nil {
			c.CloseWrite()
		} else {
			to.Close()
		}
	}()
	if b.copy(s, to, 1) == nil { // whoever has said everything wants to hear nothing either: our doors never do
		s.Close()
	} else {
		s.CancelWrite(3)
	}
}

func (b *Bridge) copy(to io.Writer, from io.Reader, way int) error {
	count := [2]*atomic.Int64{&b.up, &b.down}[way]
	buffer := make([]byte, 32<<10)
	for {
		n, err := from.Read(buffer)
		if n > 0 {
			if b.speed[way].Limit() != rate.Inf {
				b.speed[way].WaitN(b.ctx, n)
			}
			if _, e := to.Write(buffer[:n]); e != nil {
				return e
			}
			count.Add(int64(n))
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
