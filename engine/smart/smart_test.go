package smart

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/log"
	M "github.com/sagernet/sing/common/metadata"
)

// limiter is a shared bandwidth.
type limiter struct {
	mu   sync.Mutex
	rate float64
	next time.Time
}

func (l *limiter) set(rate float64) { l.mu.Lock(); l.rate = rate; l.mu.Unlock() }

func (l *limiter) wait(n int) {
	if l == nil {
		return
	}
	l.mu.Lock()
	if l.rate <= 0 {
		l.mu.Unlock()
		return
	}
	now := time.Now()
	if l.next.Before(now) {
		l.next = now
	}
	l.next = l.next.Add(time.Duration(float64(n) / l.rate * float64(time.Second)))
	d := time.Until(l.next)
	l.mu.Unlock()
	time.Sleep(d)
}

// lane is an emulated tunnel with a web server behind it.
type lane struct {
	outbound.Adapter
	rtt              atomic.Int64 // ms
	dead             atomic.Bool
	freeze           atomic.Int64 // each connection stops after this many bytes, 0 = never
	noProbe, offline atomic.Bool
	refuse           atomic.Int64 // ends each connection at this request, 0 = never
	band             limiter
	access           *limiter
	served, dials    atomic.Int64
}

func newLane(tag string, rtt int64, rate float64) *lane {
	l := &lane{Adapter: outbound.NewAdapter("lane", tag, []string{"tcp"}, nil)}
	l.rtt.Store(rtt)
	l.band.rate = rate
	return l
}

func (l *lane) sleep(ctx context.Context, n float64) error {
	for l.dead.Load() { // packets vanish
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(time.Duration(n * float64(l.rtt.Load()) * float64(time.Millisecond))):
		return nil
	}
}

func (l *lane) DialContext(ctx context.Context, network string, d M.Socksaddr) (net.Conn, error) {
	l.dials.Add(1)
	if err := l.sleep(ctx, 2); err != nil {
		return nil, err
	}
	a, b := net.Pipe()
	go l.serve(b, d)
	return a, nil
}

func (l *lane) ListenPacket(ctx context.Context, d M.Socksaddr) (net.PacketConn, error) {
	return nil, fmt.Errorf("no udp")
}

func (l *lane) serve(c net.Conn, d M.Socksaddr) {
	defer c.Close()
	r := bufio.NewReader(c)
	sent := int64(0)
	for nr := int64(1); ; nr++ {
		req, err := http.ReadRequest(r)
		if at := l.refuse.Load(); err != nil || at > 0 && nr >= at && !strings.HasPrefix(d.String(), "chat.") {
			return
		}
		probe := strings.HasPrefix(d.String(), "10.")
		if probe && l.noProbe.Load() || !probe && l.offline.Load() || strings.HasPrefix(req.URL.Path, "/poll") {
			io.Copy(io.Discard, r)
			return
		}
		l.sleep(context.Background(), 1)
		n := 0
		if i := strings.LastIndexByte(req.URL.Path, '/'); i > 0 {
			n, _ = strconv.Atoi(req.URL.Path[i+1:])
		}
		fmt.Fprintf(c, "HTTP/1.1 200 OK\r\nContent-Length: %d\r\n\r\n", n)
		for block := make([]byte, 2000); n > 0; {
			k := min(n, len(block))
			if f := l.freeze.Load(); f > 0 && sent >= f {
				io.Copy(io.Discard, r) // silence
				return
			}
			l.sleep(context.Background(), 0)
			l.access.wait(k)
			l.band.wait(k)
			if _, err = c.Write(block[:k]); err != nil {
				return
			}
			n -= k
			sent += int64(k)
			l.served.Add(int64(k))
		}
	}
}

func setup(t *testing.T, lanes ...*lane) *Smart {
	t.Helper()
	return setupWith(t, Options{}, lanes...)
}

func setupWith(t *testing.T, options Options, lanes ...*lane) *Smart {
	t.Helper()
	options.PingHosts = []string{"cf.test:80", "gs.test:80"}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Smart{ctx: ctx, logger: log.NewNOPFactory().Logger(), t0: time.Now(), state: "starting", run: ctx,
		ready: make(chan struct{}), wake: make(chan struct{}, 1), conns: map[*tracked]struct{}{},
		options: options, prefer: options.Prefer, mon: monitor{total: -1}}
	for _, l := range lanes {
		o := PathOptions{Tag: l.Tag(), Site: l.Tag()[:2], Class: l.Tag(), Probe: "10.0.0.1:80"}
		if strings.Contains(l.Tag(), "cdn") {
			o.Penalty = 2
		}
		s.paths = append(s.paths, &path{PathOptions: o, out: l})
		s.options.Paths = append(s.options.Paths, o)
	}
	go s.loop(ctx)
	go s.race(ctx, "start")
	t.Cleanup(func() {
		cancel()
		for _, e := range s.Status(true).Events {
			t.Logf("event %+v", e)
		}
	})
	return s
}

func (s *Smart) tag() string {
	if p := s.current(); p != nil {
		return p.Tag
	}
	return "-"
}

func until(t *testing.T, limit time.Duration, what string, ok func() bool) time.Duration {
	t.Helper()
	start := time.Now()
	for !ok() {
		if time.Since(start) > limit {
			t.Fatalf("%s: not within %v", what, limit)
		}
		time.Sleep(20 * time.Millisecond)
	}
	d := time.Since(start)
	t.Logf("%s after %.1f s", what, d.Seconds())
	return d
}

// page is one request of an app: true when all n bytes arrived in time.
func page(s *Smart, n int, limit time.Duration) (time.Duration, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	start := time.Now()
	c, err := s.DialContext(ctx, "tcp", M.ParseSocksaddr("site.test:443"))
	if err != nil {
		return time.Since(start), false
	}
	defer c.Close()
	c.SetDeadline(start.Add(limit))
	fmt.Fprintf(c, "GET /page/%d HTTP/1.1\r\nHost: x\r\n\r\n", n)
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		return time.Since(start), false
	}
	got, _ := io.Copy(io.Discard, resp.Body)
	return time.Since(start), got == int64(n)
}

// surf keeps loading pages like a person does and reports for how long nothing worked.
func surf(s *Smart, n int, stop <-chan struct{}) (worst func() time.Duration) {
	var mu sync.Mutex
	last, gap := time.Now(), time.Duration(0)
	for range 4 {
		go func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				if _, ok := page(s, n, 10*time.Second); ok {
					mu.Lock()
					gap = max(gap, time.Since(last))
					last = time.Now()
					mu.Unlock()
				}
				time.Sleep(300 * time.Millisecond)
			}
		}()
	}
	return func() time.Duration { mu.Lock(); defer mu.Unlock(); return max(gap, time.Since(last)) }
}

func TestStartPicksFastestDownload(t *testing.T) {
	t.Parallel()
	choked, good, gone, cdn := newLane("de-a", 30, 25_000), newLane("mt-b", 80, 2e6), newLane("de-c", 50, 2e6), newLane("de-cdn", 40, 4e6)
	gone.dead.Store(true)
	s := setup(t, choked, good, gone, cdn)
	until(t, 700*time.Millisecond, "first path", func() bool { return s.current() != nil })
	until(t, 6*time.Second, "best path", func() bool { return s.tag() == "mt-b" })
	time.Sleep(3 * time.Second)
	if s.tag() != "mt-b" {
		t.Fatal("moved away to ", s.tag())
	}
}

func TestDeadPath(t *testing.T) {
	t.Parallel()
	a, b := newLane("de-a", 60, 3e6), newLane("de-b", 100, 8e5)
	s := setup(t, a, b)
	until(t, 5*time.Second, "start", func() bool { return s.tag() == "de-a" })
	time.Sleep(4 * time.Second)
	stop := make(chan struct{})
	defer close(stop)
	worst := surf(s, 40_000, stop)
	time.Sleep(3 * time.Second)
	a.dead.Store(true)
	until(t, 7*time.Second, "left the dead path", func() bool { return s.tag() == "de-b" })
	time.Sleep(4 * time.Second)
	t.Logf("longest time without a page: %.1f s", worst().Seconds())
	if worst() > 7*time.Second {
		t.Fatal("too long")
	}
}

// A whole server goes away while a slow download runs: that looks slow at first, and comparing speeds must not hold up the
// search for a path that works.
func TestDeathOfASlowServer(t *testing.T) {
	t.Parallel()
	a, a2, a3, b := newLane("de-a", 60, 9e4), newLane("de-b", 80, 9e4), newLane("de-c", 90, 9e4), newLane("mt-d", 200, 9e4)
	s := setup(t, a, a2, a3, b)
	until(t, 5*time.Second, "start", func() bool { return s.current() != nil })
	time.Sleep(12 * time.Second)
	s.mu.Lock()
	s.active, s.mon.softNext = s.paths[0], time.Time{}
	s.mu.Unlock()
	stop := make(chan struct{})
	defer close(stop)
	surf(s, 200_000, stop)
	time.Sleep(3 * time.Second)
	for _, l := range []*lane{a, a2, a3} {
		l.dead.Store(true)
	}
	until(t, 9*time.Second, "left the dead server", func() bool { return s.tag() == "mt-d" })
}

// A video comes over a single connection. When the path dies in the middle of it, nobody asks for anything new for a while:
// the player only waits.
func TestDeathDuringOneDownload(t *testing.T) {
	t.Parallel()
	a, b := newLane("de-a", 60, 3e5), newLane("mt-b", 100, 2e5)
	s := setup(t, a, b)
	until(t, 5*time.Second, "start", func() bool { return s.tag() == "de-a" })
	time.Sleep(4 * time.Second)
	go page(s, 5_000_000, time.Minute)
	time.Sleep(3 * time.Second)
	a.dead.Store(true)
	until(t, 8*time.Second, "left the path that died", func() bool { return s.tag() == "mt-b" })
}

// Someone looks at one picture after the other over a single connection, with pauses. Each pause could be a dead path;
// finding out must cost next to nothing.
func TestPausesAreCheap(t *testing.T) {
	t.Parallel()
	a, b := newLane("de-a", 60, 3e6), newLane("mt-b", 90, 2e6)
	s := setup(t, a, b)
	until(t, 5*time.Second, "start", func() bool { return s.tag() == "de-a" })
	time.Sleep(4 * time.Second)
	tests, seen := s.probed.Load(), a.served.Load()
	c, err := s.DialContext(s.run, "tcp", M.ParseSocksaddr("site.test:443"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	r := bufio.NewReader(c)
	for range 6 {
		fmt.Fprint(c, "GET /page/60000 HTTP/1.1\r\nHost: x\r\n\r\n")
		resp, err := http.ReadResponse(r, nil)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		time.Sleep(6 * time.Second)
	}
	st := s.Status(false)
	t.Logf("tests %d KB for %d KB, switches %d", (st.Tests-tests)/1000, (a.served.Load()-seen)/1000, st.Switches)
	if st.Path != "de-a" || st.Tests-tests > 25_000 {
		t.Fatal("too nervous")
	}
}

// Many harmless alarms make the checks rare. They must not hide a path that dies while it is in use.
func TestDeathAfterFalseAlarms(t *testing.T) {
	t.Parallel()
	a, b := newLane("de-a", 60, 3e6), newLane("mt-b", 100, 8e5)
	s := setup(t, a, b)
	until(t, 5*time.Second, "start", func() bool { return s.tag() == "de-a" })
	time.Sleep(4 * time.Second)
	s.mu.Lock()
	s.mon.hardPause = time.Minute
	s.mon.hardDone()
	s.mu.Unlock()
	stop := make(chan struct{})
	defer close(stop)
	surf(s, 40_000, stop)
	time.Sleep(4 * time.Second)
	a.dead.Store(true)
	until(t, 7*time.Second, "left the dead path", func() bool { return s.tag() == "mt-b" })
}

func TestSlowDownload(t *testing.T) {
	t.Parallel()
	a, b := newLane("de-a", 60, 3e6), newLane("mt-b", 120, 8e5)
	s := setup(t, a, b)
	until(t, 5*time.Second, "start", func() bool { return s.tag() == "de-a" })
	time.Sleep(4 * time.Second)
	go page(s, 50_000_000, time.Minute)
	time.Sleep(2 * time.Second)
	a.band.set(20_000)
	until(t, 12*time.Second, "left the choked path", func() bool { return s.tag() == "mt-b" })
}

func TestFrozenConnections(t *testing.T) {
	t.Parallel()
	a, b := newLane("de-a", 60, 3e6), newLane("mt-b", 120, 8e5)
	s := setup(t, a, b)
	until(t, 5*time.Second, "start", func() bool { return s.tag() == "de-a" })
	time.Sleep(4 * time.Second)
	a.freeze.Store(20_000)
	stop := make(chan struct{})
	defer close(stop)
	surf(s, 60_000, stop)
	until(t, 20*time.Second, "left the path that freezes", func() bool { return s.tag() == "mt-b" })
}

func TestSlowPhoneConnectionChangesNothing(t *testing.T) {
	t.Parallel()
	access := &limiter{rate: 30_000}
	a, b, c := newLane("de-a", 100, 3e6), newLane("mt-b", 160, 3e6), newLane("de-c", 200, 3e6)
	a.access, b.access, c.access = access, access, access
	s := setup(t, a, b, c)
	until(t, 5*time.Second, "start", func() bool { return s.current() != nil })
	time.Sleep(12 * time.Second) // the first comparison takes long here
	before, tests := s.Status(false), s.probed.Load()
	go page(s, 5_000_000, time.Minute)
	time.Sleep(22 * time.Second)
	after := s.Status(false)
	t.Logf("switches %d -> %d, tests %d KB -> %d KB", before.Switches, after.Switches, tests/1000, after.Tests/1000)
	if after.Switches != before.Switches {
		t.Fatal("switched although the phone's own connection is slow")
	}
}

func TestLongPollsAreHarmless(t *testing.T) {
	t.Parallel()
	a, b := newLane("de-a", 60, 3e6), newLane("mt-b", 90, 2e6)
	s := setup(t, a, b)
	until(t, 5*time.Second, "start", func() bool { return s.tag() == "de-a" })
	time.Sleep(4 * time.Second)
	tests := s.probed.Load()
	for range 3 {
		go func() {
			for {
				ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
				if c, err := s.DialContext(ctx, "tcp", M.ParseSocksaddr("chat.test:443")); err == nil {
					fmt.Fprint(c, "GET /poll HTTP/1.1\r\nHost: x\r\n\r\n")
					<-ctx.Done()
					c.Close()
				}
				cancel()
			}
		}()
	}
	time.Sleep(30 * time.Second)
	st := s.Status(false)
	t.Logf("tests %d KB, switches %d", (st.Tests-tests)/1000, st.Switches)
	if st.Path != "de-a" || st.Tests-tests > 150_000 {
		t.Fatal("too nervous")
	}
}

func TestOutageAndReturn(t *testing.T) {
	t.Parallel()
	a, b := newLane("de-a", 60, 3e6), newLane("mt-b", 90, 2e6)
	s := setup(t, a, b)
	until(t, 5*time.Second, "start", func() bool { return s.tag() == "de-a" })
	time.Sleep(3 * time.Second)
	stop := make(chan struct{})
	defer close(stop)
	surf(s, 20_000, stop)
	time.Sleep(time.Second)
	a.dead.Store(true)
	b.dead.Store(true)
	until(t, 12*time.Second, "noticed", func() bool { return s.Status(false).State == "searching" })
	time.Sleep(8 * time.Second)
	b.dead.Store(false)
	until(t, 9*time.Second, "back", func() bool { return s.tag() == "mt-b" })
	if _, ok := page(s, 20_000, 5*time.Second); !ok {
		t.Fatal("no page")
	}
}

func TestExitWithoutInternet(t *testing.T) {
	t.Parallel()
	a, a2, b := newLane("de-a", 60, 3e6), newLane("de-a2", 70, 3e6), newLane("mt-b", 120, 2e6)
	s := setup(t, a, a2, b)
	until(t, 5*time.Second, "start", func() bool { return s.tag() == "de-a" })
	time.Sleep(4 * time.Second)
	stop := make(chan struct{})
	defer close(stop)
	surf(s, 20_000, stop)
	time.Sleep(time.Second)
	a.offline.Store(true)
	a2.offline.Store(true)
	until(t, 9*time.Second, "left the exit without internet", func() bool { return s.tag() == "mt-b" })
}

// The server does not know the user (any more), or something on the way ends each connection after its first packet.
func TestPathThatRefuses(t *testing.T) {
	t.Parallel()
	a, b := newLane("de-a", 60, 3e6), newLane("mt-b", 120, 2e6)
	s := setup(t, a, b)
	until(t, 5*time.Second, "start", func() bool { return s.tag() == "de-a" })
	time.Sleep(4 * time.Second)
	stop := make(chan struct{})
	defer close(stop)
	worst := surf(s, 20_000, stop)
	time.Sleep(2 * time.Second)
	a.refuse.Store(1)
	until(t, 5*time.Second, "left the path that refuses", func() bool { return s.tag() == "mt-b" })
	time.Sleep(2 * time.Second)
	t.Logf("longest time without a page: %.1f s", worst().Seconds())
	b.refuse.Store(1)
	until(t, 12*time.Second, "noticed that nobody lets it in", func() bool { return s.Status(false).State == "searching" })
}

// talk keeps opening four websites the way apps do: first the greeting, then a request on the same connection.
func talk(s *Smart) {
	for i := range 4 {
		go func() {
			for s.run.Err() == nil {
				if c, err := s.DialContext(s.run, "tcp", M.ParseSocksaddr(fmt.Sprintf("site%d.test:443", i))); err == nil {
					r := bufio.NewReader(c)
					for _, n := range []int{3000, 20_000} {
						fmt.Fprintf(c, "GET /page/%d HTTP/1.1\r\nHost: x\r\nCookie: %0200d\r\n\r\n", n, 0)
						resp, err := http.ReadResponse(r, nil)
						if err != nil {
							break
						}
						io.Copy(io.Discard, resp.Body)
					}
					c.Close()
				}
				time.Sleep(300 * time.Millisecond)
			}
		}()
	}
}

// The way in looks fine, but the connection ends as soon as the app has said hello to the website and asks for something.
func TestPathThatCuts(t *testing.T) {
	t.Parallel()
	a, b := newLane("de-a", 60, 3e6), newLane("mt-b", 120, 2e6)
	s := setup(t, a, b)
	until(t, 5*time.Second, "start", func() bool { return s.tag() == "de-a" })
	time.Sleep(4 * time.Second)
	go func() { // a chat that has been open for long goes on and must not hide the trouble
		c, err := s.DialContext(s.run, "tcp", M.ParseSocksaddr("chat.test:443"))
		if err != nil {
			return
		}
		for r := bufio.NewReader(c); s.run.Err() == nil; time.Sleep(500 * time.Millisecond) {
			fmt.Fprint(c, "GET /page/200 HTTP/1.1\r\nHost: x\r\n\r\n")
			if resp, err := http.ReadResponse(r, nil); err == nil {
				io.Copy(io.Discard, resp.Body)
			}
		}
	}()
	time.Sleep(time.Second)
	a.refuse.Store(2) // our own tests are one request each: they find nothing wrong
	talk(s)
	until(t, 8*time.Second, "left the path that cuts", func() bool { return s.tag() == "mt-b" })
	b.refuse.Store(2) // now it is everywhere the same, so moving about would not help
	time.Sleep(20 * time.Second)
	if n := s.Status(false).Switches; n > 2 {
		t.Fatal(n, " switches")
	}
}

// The only path that is left does not let everything through. Dropping it as well would help nobody.
func TestNothingBetter(t *testing.T) {
	t.Parallel()
	a, b := newLane("de-a", 60, 3e6), newLane("mt-b", 120, 2e6)
	b.dead.Store(true)
	s := setup(t, a, b)
	until(t, 5*time.Second, "start", func() bool { return s.tag() == "de-a" })
	time.Sleep(10 * time.Second)
	a.refuse.Store(2)
	talk(s)
	for end := time.Now().Add(14 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if st := s.Status(false); st.State != "on" {
			t.Fatal("gave up the only path: ", st.State)
		}
	}
}

// Connections that the app itself gives up, or that a website never answers, are not the path's fault.
func TestUnansweredByTheWebsite(t *testing.T) {
	t.Parallel()
	a, b := newLane("de-a", 60, 3e6), newLane("mt-b", 90, 2e6)
	s := setup(t, a, b)
	until(t, 5*time.Second, "start", func() bool { return s.tag() == "de-a" })
	time.Sleep(4 * time.Second)
	tests := s.probed.Load()
	for end := time.Now().Add(40 * time.Second); time.Now().Before(end); time.Sleep(250 * time.Millisecond) {
		if c, err := s.DialContext(context.Background(), "tcp", M.ParseSocksaddr("gone.test:443")); err == nil {
			fmt.Fprint(c, "GET /poll HTTP/1.1\r\nHost: x\r\n\r\n")
			time.Sleep(50 * time.Millisecond)
			c.Close()
		}
	}
	st := s.Status(false)
	t.Logf("tests %d KB, switches %d", (st.Tests-tests)/1000, st.Switches)
	if st.Path != "de-a" || st.Tests-tests > 60_000 {
		t.Fatal("too nervous")
	}
}

func TestResponderDown(t *testing.T) {
	t.Parallel()
	a, b := newLane("de-a", 60, 3e6), newLane("mt-b", 90, 2e6)
	a.noProbe.Store(true)
	b.noProbe.Store(true)
	s := setup(t, a, b)
	until(t, 4*time.Second, "start without our responder", func() bool { return s.current() != nil })
	if _, ok := page(s, 20_000, 3*time.Second); !ok {
		t.Fatal("no page")
	}
}

func TestNetworkChange(t *testing.T) {
	t.Parallel()
	a, b := newLane("de-a", 60, 3e6), newLane("mt-b", 90, 2e6)
	s := setup(t, a, b)
	until(t, 5*time.Second, "start", func() bool { return s.tag() == "de-a" })
	time.Sleep(3 * time.Second)
	a.dead.Store(true) // blocked on the new network
	s.InterfaceUpdated(context.Background())
	start := time.Now()
	if d, ok := page(s, 20_000, 5*time.Second); !ok || d > 1500*time.Millisecond {
		t.Fatal("first page after the change took ", d)
	}
	t.Logf("first page %.1f s after the change", time.Since(start).Seconds())
}

func TestPrefer(t *testing.T) {
	t.Parallel()
	a, b := newLane("de-a", 60, 3e6), newLane("mt-b", 120, 1e6)
	s := setup(t, a, b)
	until(t, 5*time.Second, "start", func() bool { return s.tag() == "de-a" })
	time.Sleep(3 * time.Second)
	s.SetPrefer("mt")
	until(t, 5*time.Second, "steered", func() bool { return s.tag() == "mt-b" })
	stop := make(chan struct{})
	defer close(stop)
	surf(s, 20_000, stop)
	time.Sleep(time.Second)
	b.dead.Store(true)
	until(t, 8*time.Second, "left it when it died", func() bool { return s.tag() == "de-a" })
}

func TestIdleCostsNothing(t *testing.T) {
	t.Parallel()
	s := setup(t, newLane("de-a", 60, 3e6), newLane("mt-b", 90, 2e6))
	time.Sleep(20 * time.Second)
	tests := s.probed.Load()
	if !s.parked.Load() {
		t.Fatal("the monitor does not rest")
	}
	time.Sleep(10 * time.Second)
	if s.probed.Load() != tests {
		t.Fatal("tests while idle")
	}
	if tests > 2*testBytes+40_000 {
		t.Fatal("start used ", tests)
	}
}

func TestCostOrder(t *testing.T) {
	a := &path{PathOptions: PathOptions{Tag: "a", Site: "de"}, secs: 0.5}
	c := &path{PathOptions: PathOptions{Tag: "c", Site: "de", Penalty: 2}, secs: 0.3}
	m := &path{PathOptions: PathOptions{Tag: "m", Site: "ca"}, secs: 1.5}
	if !(a.cost("") < m.cost("") && m.cost("") < c.cost("")) {
		t.Fatal("automatic order")
	}
	if !(m.cost("ca") < a.cost("mtl")) || math.Abs(a.cost("a")-0.5) > 1e-9 {
		t.Fatal("preferred order")
	}
}
