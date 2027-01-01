package smart

import (
	"context"
	"testing"
	"time"
)

func stateOf(s *Smart, tag string) PathStatus {
	for _, p := range s.Status(false).Paths {
		if p.Tag == tag {
			return p
		}
	}
	return PathStatus{}
}

// One missed test is not a closed path; several in a row are, and one answer opens it again.
func TestClosedOnlyAfterSeveralMisses(t *testing.T) {
	missGap = 50 * time.Millisecond
	defer func() { missGap = 20 * time.Second }()
	good, dead := newLane("de-good", 20, 2e6), newLane("ca-dead", 20, 2e6)
	s := setup(t, good, dead)
	until(t, 5*time.Second, "both answer", func() bool { return stateOf(s, "ca-dead").Alive && stateOf(s, "de-good").Alive })
	time.Sleep(time.Second)
	dead.dead.Store(true)
	for i := 1; i <= closedAfter; i++ {
		s.everyone(context.Background(), 300*time.Millisecond)
		if p := stateOf(s, "ca-dead"); p.Alive || p.Closed != (i >= closedAfter) {
			t.Fatalf("after %d tests: %+v", i, p)
		}
		time.Sleep(60 * time.Millisecond)
	}
	dead.dead.Store(false)
	s.everyone(context.Background(), 300*time.Millisecond)
	if p := stateOf(s, "ca-dead"); !p.Alive || p.Closed {
		t.Fatalf("it answers again: %+v", p)
	}
}

// Without internet nothing answers. That says nothing about the paths.
func TestOutageClosesNothing(t *testing.T) {
	missGap = 0
	defer func() { missGap = 20 * time.Second }()
	a, b := newLane("de-a", 20, 2e6), newLane("ca-b", 20, 2e6)
	s := setup(t, a, b)
	until(t, 5*time.Second, "both answer", func() bool { return stateOf(s, "de-a").Alive && stateOf(s, "ca-b").Alive })
	time.Sleep(time.Second)
	a.dead.Store(true)
	b.dead.Store(true)
	s.mu.Lock()
	for _, p := range s.paths {
		p.seen = time.Now().Add(-time.Minute)
	}
	s.mu.Unlock()
	for range closedAfter + 2 {
		s.everyone(context.Background(), 200*time.Millisecond)
	}
	for _, p := range s.Status(false).Paths {
		if p.Closed {
			t.Fatalf("closed: %+v", p)
		}
	}
}

// On a slow line everybody gets more time; on a fast one a dead path does not hold up the test.
func TestSlowLineGetsMoreTime(t *testing.T) {
	quick, slow, dead := newLane("de-quick", 300, 2e6), newLane("ca-slow", 1100, 2e6), newLane("de-dead", 20, 2e6)
	dead.dead.Store(true)
	s := setup(t, quick, slow, dead) // three round trips: 0.9 s and 3.3 s
	time.Sleep(200 * time.Millisecond)
	start := time.Now()
	s.everyone(context.Background(), 3*time.Second)
	if p := stateOf(s, "ca-slow"); !p.Alive {
		t.Fatalf("slow: %+v", p)
	}
	if took := time.Since(start); took < 5*time.Second || took > 7*time.Second {
		t.Fatal("slow line took ", took)
	}
	quick.rtt.Store(20)
	start = time.Now()
	s.everyone(context.Background(), 2500*time.Millisecond) // the shortest one in use
	if took := time.Since(start); took > 2800*time.Millisecond {
		t.Fatal("fast line took ", took)
	}
}
