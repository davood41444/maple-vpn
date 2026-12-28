package smart

import (
	"context"
	"testing"
	"time"
)

func TestMeasure(t *testing.T) {
	fast, slow, dead, choked := newLane("de-fast", 20, 2e6), newLane("ca-slow", 40, 200e3), newLane("de-dead", 20, 1e6), newLane("ca-choked", 10, 1e6)
	dead.dead.Store(true)
	choked.freeze.Store(30_000)
	s := setup(t, fast, slow, dead, choked)
	s = &Smart{ctx: s.ctx, logger: s.logger, t0: time.Now(), paths: nil, options: s.options, conns: s.conns} // one that has not started
	s.options.Measure = true
	for i, l := range []*lane{fast, slow, dead, choked} {
		s.paths = append(s.paths, &path{PathOptions: s.options.Paths[i], out: l})
	}
	calls := make(chan struct{}, 20)
	start := time.Now()
	s.Measure(context.Background(), true, func() { calls <- struct{}{} })
	if took := time.Since(start); took > 15*time.Second {
		t.Fatal("took ", took)
	}
	st := s.Status(false)
	if len(calls) != 7 || st.Path != "" { // four answers, three downloads, nothing chosen
		t.Fatal(len(calls), st.Path)
	}
	p := st.Paths
	if !p[0].Alive || p[0].Real < 1000 || p[0].Rest || p[0].Ping == 0 {
		t.Fatalf("fast: %+v", p[0])
	}
	if !p[1].Alive || p[1].Real < 100 || p[1].Real > 300 || p[1].Rest {
		t.Fatalf("slow: %+v", p[1])
	}
	if p[2].Alive || p[2].Seen == 0 {
		t.Fatalf("dead: %+v", p[2])
	}
	if !p[3].Alive || !p[3].Rest {
		t.Fatalf("choked: %+v", p[3])
	}
}

func TestMeasureStops(t *testing.T) {
	dead := newLane("de-dead", 20, 1e6)
	dead.dead.Store(true)
	s := setup(t, dead)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	s.Measure(ctx, true, func() {})
	if time.Since(start) > time.Second {
		t.Fatal("did not stop")
	}
}
