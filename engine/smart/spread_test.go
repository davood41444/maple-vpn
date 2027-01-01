package smart

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	M "github.com/sagernet/sing/common/metadata"
)

func together(t *testing.T, on bool, lanes ...*lane) *Smart {
	s := setup(t, lanes...)
	s.mu.Lock()
	s.options.Spread = on
	s.mu.Unlock()
	until(t, 8*time.Second, "all are measured", func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.active != nil && s.active.secs > 0 && s.raceStop == nil
	})
	return s
}

// load: six downloads at a time, like an app full of pictures. Returns KB/s.
func load(s *Smart, n int, d time.Duration) int {
	var got atomic.Int64
	var all sync.WaitGroup
	end := time.Now().Add(d)
	for range 6 {
		all.Add(1)
		go func() {
			defer all.Done()
			for time.Now().Before(end) {
				if _, ok := page(s, n, 8*time.Second); ok && time.Now().Before(end) {
					got.Add(int64(n))
				}
			}
		}()
	}
	all.Wait()
	return int(float64(got.Load()) / d.Seconds() / 1000)
}

// Every path is slowed down for itself: together they are clearly faster. Everything leaves at the same server.
func TestTogetherIsFaster(t *testing.T) {
	t.Parallel()
	make3 := func() []*lane {
		return []*lane{newLane("de-a", 60, 250e3), newLane("de-b", 70, 220e3), newLane("de-c", 80, 180e3), newLane("ca-d", 90, 240e3)}
	}
	alone := load(together(t, false, make3()...), 60_000, 8*time.Second)
	lanes := make3()
	s := together(t, true, lanes...)
	other := lanes[3].served.Load()
	stop := make(chan struct{})
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(time.Second):
				s.mu.Lock()
				line, n := "", map[*path]int{}
				for c := range s.conns {
					n[c.p]++
				}
				for _, q := range s.paths {
					line += fmt.Sprintf("  %s rx %d pace %.0f live %.0f rtt %d open %d", q.Tag, q.rx.Load()/1000, q.pace/1000, q.live/1000, q.rtt.Milliseconds(), n[q])
				}
				s.mu.Unlock()
				t.Log(line)
			}
		}
	}()
	both := load(s, 60_000, 8*time.Second)
	close(stop)
	t.Logf("one path %d KB/s, together %d KB/s", alone, both)
	if both*10 < alone*18 {
		t.Fatal("not faster")
	}
	if n := lanes[3].served.Load() - other; n > 0 && s.current().Site == "de" {
		t.Log("abroad: ", n) // tests are allowed there, pages are not: see TestTogetherStaysAtOneServer
	}
}

// The user's own line is the narrow place: nothing to win, and nothing may be lost.
func TestTogetherOnANarrowLine(t *testing.T) {
	t.Parallel()
	run := func(on bool) int {
		line := &limiter{rate: 200e3}
		var lanes []*lane
		for i, tag := range []string{"de-a", "de-b", "de-c"} {
			l := newLane(tag, int64(60+10*i), 2e6)
			l.access = line
			lanes = append(lanes, l)
		}
		return load(together(t, on, lanes...), 40_000, 8*time.Second)
	}
	alone, both := run(false), run(true)
	t.Logf("one path %d KB/s, together %d KB/s", alone, both)
	if both*100 < alone*88 {
		t.Fatal("slower")
	}
}

// A helper dies while pages load over it: they come over the others, and nothing hangs for long.
func TestTogetherLosesAHelper(t *testing.T) {
	t.Parallel()
	a, b, c := newLane("de-a", 60, 400e3), newLane("de-b", 70, 350e3), newLane("de-c", 80, 300e3)
	s := together(t, true, a, b, c)
	stop := make(chan struct{})
	worst := surf(s, 50_000, stop)
	time.Sleep(3 * time.Second)
	active := s.tag()
	for _, l := range []*lane{a, b, c} {
		if l.Tag() != active {
			l.dead.Store(true)
			break
		}
	}
	time.Sleep(12 * time.Second)
	close(stop)
	if w := worst(); w > 3*time.Second {
		t.Fatal("nothing worked for ", w)
	}
	if s.tag() != active {
		t.Fatal("the active path changed")
	}
}

func TestTogetherStaysAtOneServer(t *testing.T) {
	t.Parallel()
	s := together(t, true, newLane("de-a", 60, 300e3), newLane("de-b", 70, 300e3), newLane("ca-c", 80, 300e3), newLane("ca-d", 80, 300e3), newLane("de-cdn", 50, 300e3))
	seen := map[string]int{}
	site := s.current().Site
	var open []interface{ Close() error }
	for range 12 {
		c, err := s.DialContext(context.Background(), "tcp", M.ParseSocksaddr("site.test:443"))
		if err != nil {
			t.Fatal(err)
		}
		open = append(open, c)
		seen[c.(*trackedConn).t.p.Tag]++
	}
	for _, c := range open {
		c.Close()
	}
	t.Log(site, seen)
	for tag := range seen {
		if tag[:2] != site || tag == "de-cdn" {
			t.Fatal("wrong path ", tag)
		}
	}
	if len(seen) < 2 {
		t.Fatal("only one path")
	}
	s.mu.Lock()
	s.prefer = Pin + s.active.Tag // chosen by hand: only this one
	p := s.active
	s.mu.Unlock()
	for range 5 {
		if q, _ := s.share(p); q != p {
			t.Fatal("another path than the chosen one")
		}
	}
}

// A helper is choked while pages load over it, but it still answers: it must not hold up what the others could do.
func TestTogetherWithAChokedHelper(t *testing.T) {
	t.Parallel()
	run := func(on bool) int {
		lanes := []*lane{newLane("de-a", 60, 300e3), newLane("de-b", 70, 280e3), newLane("de-c", 80, 260e3)}
		s := together(t, on, lanes...)
		load(s, 60_000, 4*time.Second)
		for _, l := range lanes {
			if l.Tag() != s.tag() {
				l.band.set(15e3)
			}
		}
		first := load(s, 60_000, 9*time.Second) // what was running on the choked ones still has to finish
		after := load(s, 60_000, 9*time.Second)
		t.Logf("together %v: %d, then %d KB/s", on, first, after)
		return after
	}
	var alone, both int
	var wait sync.WaitGroup
	wait.Add(2)
	go func() { alone = run(false); wait.Done() }()
	go func() { both = run(true); wait.Done() }()
	wait.Wait()
	t.Logf("one path %d KB/s, together %d KB/s", alone, both)
	if both*100 < alone*92 {
		t.Fatal("held up")
	}
}
