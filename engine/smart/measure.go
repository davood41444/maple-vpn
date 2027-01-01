package smart

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// The user may want to know the paths before connecting. The engine then runs without the VPN and without choosing
// anything ("measure" in the options), and only measures.
const (
	measurePing  = 7 * time.Second
	measureTime  = 2500 * time.Millisecond
	measureBytes = 800_000 // enough to get past the start of a connection, and past what a choking network lets through
	measureSlow  = 40_000  // bytes/s: not usable, although it answers
)

// Measure asks all paths, a few at a time, whether they answer, then downloads over one after the other: together they would share
// the line of the phone. progress is called after every result.
func (s *Smart) Measure(ctx context.Context, speed bool, progress func()) {
	for range 20 { // the phone tells its network a moment after the start
		if s.netKind() != "none" || ctx.Err() != nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	var all sync.WaitGroup
	for i, p := range s.turns("", "") {
		all.Add(1)
		go func() {
			defer all.Done()
			if !myTurn(ctx, i) {
				return
			}
			ctx, cancel := context.WithTimeout(ctx, measurePing)
			defer cancel()
			s.ping(ctx, p, false)
			progress()
		}()
	}
	all.Wait()
	if !speed {
		return
	}
	s.mu.Lock()
	var list []*path
	for _, p := range s.paths {
		if p.alive && p.Probe != "" {
			list = append(list, p)
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].rtt < list[j].rtt })
	s.mu.Unlock()
	done := map[string]bool{} // the same server over another address tells nothing new
	for _, p := range list {
		if ctx.Err() != nil {
			return
		}
		if done[family(p.Tag)] {
			continue
		}
		done[family(p.Tag)] = true
		s.throughput(ctx, p)
		progress()
	}
}

func (s *Smart) throughput(parent context.Context, p *path) {
	s.mu.Lock()
	rtt := p.rtt
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(parent, measureTime+rtt)
	defer cancel()
	var got atomic.Int64
	start := time.Now()
	s.get(ctx, p, p.Probe, fmt.Sprintf("/d/%d", measureBytes), &got)
	took := time.Since(start)
	if parent.Err() != nil {
		return
	}
	took -= min(rtt, took*4/5)
	s.mu.Lock()
	defer s.mu.Unlock()
	p.top, p.topAt = float64(got.Load())/took.Seconds(), time.Now()
	if p.top < measureSlow {
		p.benched = time.Now().Add(time.Hour)
	}
}
