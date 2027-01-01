package smart

import (
	"math/bits"
	"time"
)

// Together ("spread" in the options): networks often slow down or cut every tunnel for itself. New connections are then
// shared out among the active path and up to two others that leave at the same server, so that websites keep seeing one
// address. The active path stays the one that is watched and tested; a helper that stops answering is sent away.
const (
	helpers     = 2
	helperSlow  = 4.0     // a helper may be so many times slower than the active path
	oneLoad     = 60_000. // bytes: about what one connection of an app brings
	helpsFor    = 15_000  // ms: so long after its last data the user still sees it as helping
	helperCrawl = 6       // ticks
	helperQuiet = 3500 * time.Millisecond
	helperAway  = 2 * time.Minute // doubles every time, up to
	helperGone  = 30 * time.Minute
)

// helps: may q carry connections next to p? Call with s.mu held.
func (s *Smart) helps(q, p *path, now time.Time) bool {
	return q != p && q.Site == p.Site && q.Class != p.Class && q.Penalty == 0 && q.alive && now.After(q.benched) &&
		now.After(q.away) && q.pace > 0 && q.pace*helperSlow >= p.pace
}

// share chooses the path for one new connection: the one that will be through with it first, going by how fast it is and
// how many connections are loading over it right now. Call opened once the connection is there or has failed.
func (s *Smart) share(p *path) (chosen *path, opened func()) {
	if !s.options.Spread {
		return p, func() {}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pinned() || p.Penalty > 0 || p.pace == 0 { // chosen by hand, a last resort, or nothing is known yet
		return p, func() {}
	}
	now, ms := time.Now(), s.ms()
	team := []*path{p}
	for range helpers {
		var best *path
		for _, q := range s.paths {
			if s.helps(q, p, now) && !in(team, q) && (best == nil || q.pace > best.pace) {
				best = q
			}
		}
		if best == nil {
			break
		}
		team = append(team, best)
	}
	busy := map[*path]int{}
	for t := range s.conns {
		if !t.udp && (t.busy != 0 || ms-t.born < 1000) {
			busy[t.p]++
		}
	}
	through := func(q *path) float64 { return 2*q.rtt.Seconds() + float64(busy[q]+q.opening+1)*oneLoad/q.pace }
	best := p
	for _, q := range team[1:] {
		if through(q) < through(best) {
			best = q
		}
	}
	best.opening++
	return best, func() {
		s.mu.Lock()
		best.opening--
		s.mu.Unlock()
	}
}

func in(team []*path, p *path) bool {
	for _, q := range team {
		if q.Class == p.Class {
			return true
		}
	}
	return false
}

// rest: q does not help for a while, longer every time. Call with s.mu held.
func (q *path) rest() {
	if time.Now().Before(q.away) {
		return
	}
	q.awayFor = min(max(q.awayFor*2, helperAway), helperGone)
	q.away = time.Now().Add(q.awayFor)
}

// dismiss sends a helper away and closes what hangs on it, so that apps ask again over a path that works. Call with s.mu
// held.
func (s *Smart) dismiss(q *path) {
	if q == s.active || time.Now().Before(q.away) {
		return
	}
	q.rest()
	now := s.ms()
	for t := range s.conns {
		if t.p == q && !t.udp && (t.waiting(now) || t.busy == 0 && t.askedAt.Load() != 0) {
			go t.closer.Close()
		}
	}
}

// helpersSilent: requests over a helper stay without an answer and nothing else comes in over it. Call with s.mu held.
func (s *Smart) helpersSilent(now int64) {
	var silent []*path
	for t := range s.conns {
		if q := t.p; q != s.active && !t.udp && t.waiting(now) && now-q.lastRx.Load() >= helperQuiet.Milliseconds() {
			silent = append(silent, q)
		}
	}
	for _, q := range silent {
		s.dismiss(q)
	}
}

// learn keeps the speed of every path up to date from the user's own traffic. Several connections that load at the same
// time show what a path can do; less than that only shows that it can do at least so much. Call with s.mu held.
func (s *Smart) learn() {
	busy, loading, now := map[*path]int{}, map[*path]bool{}, s.ms()
	for t := range s.conns {
		if t.udp {
			continue
		}
		if t.busy&0b111 == 0b111 {
			busy[t.p]++
		}
		if now-t.born > 1000 && bits.OnesCount8(t.busy) >= 3 {
			loading[t.p] = true
		}
	}
	for _, q := range s.paths {
		rx := q.rx.Load()
		q.live = q.live*0.8 + float64(max(rx-q.tickRx, 0))/tick.Seconds()*0.2
		q.tickRx = rx
		if q.live > q.pace {
			q.pace = q.live
		} else if busy[q] >= 2 {
			q.pace += (q.live - q.pace) * 0.05
		}
		if a := s.active; a == nil || q == a || !loading[q] || q.live*helperSlow >= a.pace {
			q.crawls = 0
		} else if q.crawls++; q.crawls >= helperCrawl { // what runs on it may finish, nothing new is added
			q.crawls = 0
			q.rest()
		}
	}
}

// measured: a comparison has just timed q, in bytes/s. What the user's own traffic has shown counts more. Call with s.mu
// held.
func (q *path) measured(rate float64) { q.pace = max(q.pace*0.7, rate) }

// total is what the user received over all paths.
func (s *Smart) total(p *path) int64 {
	if !s.options.Spread {
		return p.rx.Load()
	}
	n := int64(0)
	for _, q := range s.paths {
		n += q.rx.Load()
	}
	return n
}
