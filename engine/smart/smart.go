// Package smart is a sing-box outbound that chooses among several tunnels ("paths") by watching the traffic itself.
//
// The usual latency test keeps choosing a path that answers quickly but chokes as soon as something is downloaded, which
// is exactly how filtered networks treat a tunnel they dislike. This outbound instead
//   - races the paths when it starts or when the phone changes network, then compares real downloads;
//   - notices within seconds when requests stop being answered, or a download crawls, and compares again;
//   - starts a second attempt over another path when opening a connection takes too long;
//   - keeps CDN paths as a last resort (penalty) and can be steered (prefer).
package smart

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/log"
	E "github.com/sagernet/sing/common/exceptions"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
	"github.com/sagernet/sing/service"
	"github.com/sagernet/sing/service/pause"
)

const Type = "smart"

type PathOptions struct {
	Tag     string  `json:"tag"`
	Site    string  `json:"site,omitempty"`    // where the traffic leaves: de, ca ...
	Class   string  `json:"class,omitempty"`   // paths of one class fail together (same server, same kind of protocol)
	Probe   string  `json:"probe,omitempty"`   // host:port of our speed-test responder, reached through the path
	Penalty float64 `json:"penalty,omitempty"` // seconds added to its measured time: keeps a path as a last resort
}

type Options struct {
	Paths     []PathOptions `json:"paths"`
	Prefer    string        `json:"prefer,omitempty"`     // a site to favour, or the path that the user chose
	StateFile string        `json:"state_file,omitempty"` // remembers the last good path for Wi-Fi and for mobile data
	PingHosts []string      `json:"ping_hosts,omitempty"` // public pages without content: is an exit online?

	Spread bool `json:"spread,omitempty"` // use several paths at the same time: see spread.go

	Measure bool `json:"measure,omitempty"` // only Measure is called, no traffic comes: see measure.go

	// Some websites refuse the address of one of our servers. Site -> names that had better leave there.
	Via map[string][]string `json:"via,omitempty"`
}

const (
	testBytes   = 160_000 // a full comparison
	checkBytes  = 100_000 // a comparison while the user is waiting; must exceed what a choking network lets through first
	preferPush  = 3.0     // seconds added to the paths that are not in the preferred country
	closedAfter = 3       // so many tests in a row without an answer: the network does not let this path through
	pinPush     = 1000.0  // the same when the user chose one path: another one is only used while that one is dead
)

var missGap = 20 * time.Second // tests that follow each other faster count as one

type path struct {
	PathOptions
	out adapter.Outbound

	rx, tx atomic.Int64
	lastRx atomic.Int64 // ms
	// ms: when the latest connection was opened that got more than one answer
	lastGood atomic.Int64

	// guarded by Smart.mu
	alive    bool
	rtt      time.Duration // time to the first answer of a new connection
	secs     float64       // time for testBytes, 0 = never measured
	guess    bool          // secs comes from a test that was stopped early
	seen     time.Time     // last probe result
	misses   int           // tests in a row without an answer while another path did answer
	missAt   time.Time
	benched  time.Time // not chosen before this: it went bad recently
	benchFor time.Duration
	away     time.Time // does not help the active path before this
	awayFor  time.Duration
	pace     float64 // bytes/s it can carry, as far as known
	live     float64 // bytes/s right now
	tickRx   int64
	crawls   int     // ticks in a row in which it was far too slow for a helper
	opening  int     // connections that were given to it and are not open yet
	top      float64 // bytes/s of the fastest real download of the last minutes
	topAt    time.Time
}

type Smart struct {
	outbound.Adapter
	ctx     context.Context
	logger  log.ContextLogger
	manager adapter.OutboundManager
	network adapter.NetworkManager
	pause   pause.Manager
	options Options
	t0      time.Time

	mu       sync.Mutex
	paths    []*path
	active   *path
	lost     *path // the active path before an outage
	since    time.Time
	movedAt  int64         // ms: when one path replaced another
	ready    chan struct{} // closed as long as there is an active path
	prefer   string
	state    string // starting, on, searching
	leaving  int    // checks that run because the path in use is not, or no longer, the right one
	switches int
	events   []Event
	conns    map[*tracked]struct{}
	raceStop context.CancelFunc // set while a race runs
	raceGen  int
	saved    string
	run      context.Context // ends with the VPN; nil before the start
	mon      monitor

	wake    chan struct{}
	parked  atomic.Bool
	likely  *path // while none is in use: the one that was best last time
	early   int   // headStarts on their way
	lastUse atomic.Int64
	probed  atomic.Int64 // bytes spent on tests
}

func RegisterOutbound(registry *outbound.Registry) {
	outbound.Register[Options](registry, Type, New)
}

var (
	_       adapter.Outbound                = (*Smart)(nil)
	_       adapter.InterfaceUpdateListener = (*Smart)(nil)
	current atomic.Pointer[Smart]
)

// Notify, when set, is called after the active path or the state changed.
var Notify atomic.Pointer[func()]

func changed() {
	if f := Notify.Load(); f != nil {
		go (*f)()
	}
}

// Current is the running instance, for the user interface. Nil when the VPN is off.
func Current() *Smart { return current.Load() }

func New(ctx context.Context, router adapter.Router, logger log.ContextLogger, tag string, options Options) (adapter.Outbound, error) {
	if len(options.Paths) == 0 {
		return nil, E.New("missing paths")
	}
	if len(options.PingHosts) == 0 {
		options.PingHosts = []string{"cp.cloudflare.com:80", "www.gstatic.com:80"}
	}
	var tags []string
	for _, p := range options.Paths {
		tags = append(tags, p.Tag)
	}
	return &Smart{
		Adapter: outbound.NewAdapter(Type, tag, []string{N.NetworkTCP, N.NetworkUDP}, tags),
		ctx:     ctx, logger: logger, options: options, prefer: options.known(options.Prefer),
		manager: service.FromContext[adapter.OutboundManager](ctx),
		network: service.FromContext[adapter.NetworkManager](ctx),
		pause:   service.FromContext[pause.Manager](ctx),
		t0:      time.Now(), state: "starting",
		ready: make(chan struct{}), wake: make(chan struct{}, 1), conns: map[*tracked]struct{}{},
	}, nil
}

func (s *Smart) Start(stage adapter.StartStage, scope *adapter.Scope) error {
	switch stage {
	case adapter.StartStateStart:
		for i, o := range s.options.Paths {
			out, loaded := s.manager.Outbound(o.Tag)
			if !loaded {
				return E.New("path ", i, " not found: ", o.Tag)
			}
			if o.Class == "" {
				o.Class = o.Tag
			}
			s.paths = append(s.paths, &path{PathOptions: o, out: out})
		}
	case adapter.StartStateStarted:
		if s.options.Measure {
			return nil
		}
		ctx, cancel := context.WithCancel(s.ctx)
		s.mu.Lock()
		s.run = ctx
		s.mu.Unlock()
		current.Store(s)
		scope.Add(func() error {
			cancel()
			current.CompareAndSwap(s, nil)
			return nil
		})
		go s.loop(ctx)
		go s.race(ctx, "start")
	}
	return nil
}

// InterfaceUpdated: Wi-Fi <-> mobile data, or a new Wi-Fi. What worked a moment ago may be blocked here.
func (s *Smart) InterfaceUpdated(ctx context.Context) {
	if s.options.Measure || s.pause != nil && (s.pause.IsDevicePaused() || s.pause.IsNetworkPaused()) {
		return
	}
	s.mu.Lock()
	run := s.run
	for _, p := range s.paths {
		p.alive, p.benched, p.benchFor, p.secs, p.misses = false, time.Time{}, 0, 0, 0
		p.away, p.awayFor, p.pace = time.Time{}, 0, 0
	}
	s.mon = monitor{total: -1}
	s.mu.Unlock()
	if run != nil {
		go s.race(run, "network")
	}
}

func (s *Smart) ms() int64 { return time.Since(s.t0).Milliseconds() }

func (p *path) penalty(prefer string) float64 {
	switch {
	case prefer == "" || p.Site == prefer || p.Tag == prefer || p.is(prefer):
		return p.Penalty
	case strings.HasPrefix(prefer, Pin):
		return p.Penalty + pinPush
	}
	return p.Penalty + preferPush
}

// cost orders paths: measured seconds plus penalty; unmeasured ones are guessed from their latency.
func (p *path) cost(prefer string) float64 {
	c := p.secs
	if c == 0 {
		c = 1.2 + 6*p.rtt.Seconds()
	}
	return c + p.penalty(prefer)
}

// alternates: other paths worth trying instead of p, best first.
// sameSite puts paths with the same exit address first, so that websites do not see the user jump between countries.
func (s *Smart) alternates(p *path, sameSite bool) []*path {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	var out []*path
	for _, q := range s.paths {
		if q != p {
			out = append(out, q)
		}
	}
	rank := func(q *path) float64 {
		c := q.cost(s.prefer)
		if !q.alive {
			c += 5
		}
		if now.Before(q.benched) {
			c += 20
		}
		if p != nil {
			if sameSite && q.Site != p.Site {
				c += 10
			}
			if q.Class == p.Class {
				c += 4 // it probably has the same problem
			}
		}
		return c
	}
	sort.SliceStable(out, func(i, j int) bool { return rank(out[i]) < rank(out[j]) })
	return out
}

// distinct keeps the best path of each class.
func distinct(paths []*path, n int) []*path {
	seen := map[string]bool{}
	var out []*path
	for _, p := range paths {
		if !seen[p.Class] && len(out) < n {
			seen[p.Class] = true
			out = append(out, p)
		}
	}
	return out
}

// pick returns the active path, waiting for the first one after a start or a complete outage.
func (s *Smart) pick(ctx context.Context) (*path, error) {
	deadline := time.NewTimer(10 * time.Second)
	defer deadline.Stop()
	for {
		s.mu.Lock()
		p, ready := s.active, s.ready
		s.mu.Unlock()
		if p != nil {
			return p, nil
		}
		select {
		case <-ready:
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-deadline.C:
			return nil, E.New("no working path yet")
		}
	}
}

func (s *Smart) DialContext(ctx context.Context, network string, destination M.Socksaddr) (net.Conn, error) {
	s.touch()
	early := s.ahead(ctx, network, destination)
	p, err := s.pick(ctx)
	if err != nil {
		early.drop()
		return nil, err
	}
	p = s.via(p, destination)
	if early != nil && early.p == p {
		return s.dialTCP(ctx, p, network, destination, early)
	}
	early.drop()
	if N.NetworkName(network) == N.NetworkUDP {
		conn, err := p.out.DialContext(ctx, network, destination)
		if err != nil {
			return nil, err
		}
		return s.track(conn, p, destination, true, nil), nil
	}
	p, opened := s.share(p)
	defer opened()
	return s.dialTCP(ctx, p, network, destination, nil)
}

// headStart is a connection that is being opened over the path that will probably be used, while that one is still being
// asked whether it works. Nothing is sent over it before.
type headStart struct {
	p       *path
	results chan attempt
	cancel  context.CancelFunc
}

const headStarts = 4 // so many at a time

// ahead begins with one while no path is in use yet. Nil otherwise.
func (s *Smart) ahead(ctx context.Context, network string, destination M.Socksaddr) *headStart {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active != nil || s.likely == nil || s.early >= headStarts || N.NetworkName(network) != N.NetworkTCP {
		return nil
	}
	s.early++
	ctx, cancel := context.WithCancel(ctx)
	h := &headStart{s.likely, make(chan attempt, 3), cancel}
	go func() {
		conn, err := h.p.out.DialContext(ctx, network, destination)
		s.mu.Lock()
		s.early--
		s.mu.Unlock()
		h.results <- attempt{h.p, conn, err, cancel}
	}()
	return h
}

func (h *headStart) drop() {
	if h == nil {
		return
	}
	h.cancel()
	go func() {
		if a := <-h.results; a.conn != nil {
			a.conn.Close()
		}
	}()
}

type attempt struct {
	p      *path
	conn   net.Conn
	err    error
	cancel context.CancelFunc
}

// dialTCP opens the connection over p; when that fails or takes too long a second and a third path join in, and the
// first one that is through wins. early may be the first of them, already on its way.
func (s *Smart) dialTCP(ctx context.Context, p *path, network string, destination M.Socksaddr, early *headStart) (net.Conn, error) {
	results := make(chan attempt, 3)
	if early != nil {
		results = early.results
	}
	start := func(p *path) {
		actx, cancel := context.WithCancel(ctx)
		go func() {
			conn, err := p.out.DialContext(actx, network, destination)
			results <- attempt{p, conn, err, cancel}
		}()
	}
	s.mu.Lock()
	patience := min(max(3*p.rtt+400*time.Millisecond, 900*time.Millisecond), 2500*time.Millisecond)
	s.mu.Unlock()
	if early == nil {
		start(p)
	}
	running, others := 1, []*path(nil)
	next := func() bool {
		if others == nil {
			others = s.alternates(p, true)
		}
		if len(others) == 0 || running >= 3 {
			return false
		}
		start(others[0])
		others = others[1:]
		running++
		return true
	}
	timer := time.NewTimer(patience)
	defer timer.Stop()
	var firstErr error
	for pending := 1; pending > 0; {
		select {
		case r := <-results:
			pending--
			if r.err == nil {
				if pending > 0 {
					go func(n int) { // the slower attempts
						for ; n > 0; n-- {
							if l := <-results; l.err == nil {
								l.cancel()
								l.conn.Close()
							} else {
								l.cancel()
							}
						}
					}(pending)
				}
				return s.track(r.conn, r.p, destination, false, r.cancel), nil
			}
			r.cancel()
			if ctx.Err() != nil {
				return nil, r.err
			}
			if firstErr == nil {
				firstErr = r.err
			}
			if r.p == p {
				s.failed(p, alias(destination), s.ms())
				if s.options.Spread {
					s.mu.Lock()
					s.dismiss(p)
					s.mu.Unlock()
				}
			}
			if next() {
				pending++
			}
		case <-timer.C:
			if running == 1 {
				s.late(p)
			}
			if next() {
				pending++
				timer.Reset(patience)
			}
		}
	}
	return nil, firstErr
}

func (s *Smart) ListenPacket(ctx context.Context, destination M.Socksaddr) (net.PacketConn, error) {
	s.touch()
	p, err := s.pick(ctx)
	if err != nil {
		return nil, err
	}
	conn, err := p.out.ListenPacket(ctx, destination)
	if err != nil {
		s.late(p)
		return nil, err
	}
	return s.trackPacket(conn, p), nil
}

// use makes p the active path. cut also closes what is still open on the old one, so that apps reconnect at once
// instead of hanging; without it, running downloads finish where they started.
func (s *Smart) use(p *path, why string, cut bool, oldRate, newRate int) {
	s.mu.Lock()
	old := s.active
	if old == p {
		s.state = "on"
		s.mu.Unlock()
		return
	}
	s.active, s.since, s.state = p, time.Now(), "on"
	if old == nil {
		close(s.ready)
		old, s.lost = s.lost, nil
	}
	if old != nil && old != p {
		s.switches++
		s.movedAt = s.ms()
		time.AfterFunc(arriving*time.Millisecond, changed)
	}
	var closers []io.Closer
	if cut {
		for t := range s.conns {
			if t.p == old || t.p != p && !s.options.Spread {
				closers = append(closers, t.closer)
			}
		}
	}
	ev := Event{Time: time.Now().Unix(), Kind: "switch", To: p.Tag, Why: why, OldRate: oldRate, NewRate: newRate}
	if old == p {
		ev.Kind = "up"
	} else if old != nil {
		ev.From = old.Tag
	}
	s.addEvent(ev)
	s.mon.reset()
	s.mu.Unlock()
	s.logger.Info("path ", ev.From, " -> ", p.Tag, " (", why, ")")
	changed()
	for _, c := range closers {
		c.Close()
	}
}

// bench keeps a path that just went bad out of the choice for a while, longer every time.
func (s *Smart) bench(p *path) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p.benchFor == 0 || time.Since(p.benched) > 20*time.Minute {
		p.benchFor = 45 * time.Second
	} else {
		p.benchFor = min(p.benchFor*2, 10*time.Minute)
	}
	p.benched = time.Now().Add(p.benchFor)
}

// lose: no path is known to work at the moment. New connections wait in pick() until race() finds one.
func (s *Smart) lose(why string) {
	s.mu.Lock()
	if s.active != nil {
		s.lost = s.active
		s.active = nil
		s.ready = make(chan struct{})
		if why == "lost" {
			s.addEvent(Event{Time: time.Now().Unix(), Kind: "down", From: s.lost.Tag})
		}
	}
	s.state = "searching"
	if why == "start" {
		s.state = "starting"
	}
	s.mu.Unlock()
	changed()
}

// SetPrefer steers to a site or to a single path ("" = automatic). A dead path is left all the same.
func (s *Smart) SetPrefer(v string) {
	v = s.options.known(v)
	s.mu.Lock()
	changed := s.prefer != v
	s.prefer = v
	run := s.run
	s.mu.Unlock()
	if changed && run != nil {
		go s.race(run, "prefer")
	}
}

// Recheck compares the paths again now (the "find a better path" button).
func (s *Smart) Recheck() {
	s.mu.Lock()
	run := s.run
	s.mu.Unlock()
	if run != nil {
		go s.race(run, "manual")
	}
}

// netKind is wifi, cellular, ethernet ..., or "none" when the device has no network at all.
func (s *Smart) netKind() string {
	if s.network != nil {
		if m := s.network.InterfaceMonitor(); m != nil && m.DefaultInterface() == nil {
			return "none"
		}
		if i := s.network.DefaultNetworkInterface(); i != nil {
			return i.Type.String()
		}
	}
	return "net"
}

// loadState: the path that was best last time in this kind of network, and the last resort that worked best there.
func (s *Smart) loadState() (best, reserve string) {
	if s.options.StateFile == "" {
		return
	}
	m := map[string]string{}
	if b, err := os.ReadFile(s.options.StateFile); err == nil {
		json.Unmarshal(b, &m)
	}
	kind := s.netKind()
	return m[kind], m[kind+" reserve"]
}

// reserve is the best last resort that has answered.
func (s *Smart) reserve() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var best *path
	for _, p := range s.paths {
		if p.Penalty > 0 && p.alive && (best == nil || p.cost("") < best.cost("")) {
			best = p
		}
	}
	if best == nil {
		return ""
	}
	return best.Tag
}

func (s *Smart) saveState(tag, reserve string) {
	if s.options.StateFile == "" {
		return
	}
	kind := s.netKind()
	if now := kind + " " + tag + " " + reserve; kind == "none" || s.saved == now {
		return
	} else {
		s.saved = now
	}
	m := map[string]string{}
	if b, err := os.ReadFile(s.options.StateFile); err == nil {
		json.Unmarshal(b, &m)
	}
	m[kind] = tag
	if reserve != "" { // else the old one: it may only have been left out today
		m[kind+" reserve"] = reserve
	}
	if b, err := json.Marshal(m); err == nil {
		os.WriteFile(s.options.StateFile, b, 0o600)
	}
}
