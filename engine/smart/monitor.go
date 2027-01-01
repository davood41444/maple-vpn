package smart

import (
	"context"
	"errors"
	"math/bits"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

const (
	tick       = 500 * time.Millisecond
	answerTime = 3000                    // ms without an answer until a request counts as waiting
	idleAfter  = 15_000                  // ms without traffic until the monitor sleeps
	slowRate   = 60_000                  // bytes/s: a running download below this is worth a comparison
	deadRate   = 40_000                  // bytes/s: below this, open connections are moved too
	topAge     = 10 * time.Minute        // how long the fastest real download is remembered
	healthy    = 100_000                 // bytes on one connection above slowRate prove that a path is not choked
	solo       = 1200 * time.Millisecond // a healthy path passes the check in this time and the others need no test
	settle     = 3 * time.Minute         // between two switches that only make things faster
	trialTime  = 8 * time.Second         // no test takes longer
	inARow     = 3                       // so many different websites in a row came to nothing: do not believe the test
)

// Event is one line of the history shown in the app and sent with a problem report. It never names a website.
type Event struct {
	Time    int64  `json:"t"`
	Kind    string `json:"k"` // switch, down, stay
	From    string `json:"from,omitempty"`
	To      string `json:"to,omitempty"`
	Why     string `json:"why,omitempty"`
	OldRate int    `json:"old,omitempty"` // KB/s
	NewRate int    `json:"new,omitempty"`
}

func (s *Smart) addEvent(e Event) { // under mu
	s.events = append(s.events, e)
	if len(s.events) > 60 {
		s.events = s.events[len(s.events)-60:]
	}
}

type miss struct{ born, at int64 } // when it was opened and when it ended, in ms

// monitor is what the watcher knows about the active path. Guarded by Smart.mu.
type monitor struct {
	total    int64
	window   [8]int64 // bytes received per tick
	n        int
	recent   float64 // decaying count of received bytes, about the last 10 s
	goodAt   time.Time
	losses   int
	lossAt   time.Time
	bad      map[uint64]miss // connections that came to nothing lately, the last one for each destination
	checking bool

	softNext, fullNext              time.Time
	hardPause, softPause, fullPause time.Duration
	hardAt, softAt                  time.Time
	hardMark, fullMark              int64
	doubtNext                       time.Time
	pinNext                         time.Time // when to look whether the chosen path is back
	doubtPause                      time.Duration
}

func (m *monitor) reset() { // the active path changed
	m.total, m.n, m.recent, m.losses, m.bad, m.goodAt = -1, 0, 0, 0, nil, time.Time{}
	m.hardAt, m.hardPause = time.Time{}, 0
	if next := time.Now().Add(8 * time.Second); m.softNext.Before(next) {
		m.softNext = next // let it settle first
	}
}

func (m *monitor) push(total int64) {
	if m.total < 0 {
		m.total = total
	}
	d := total - m.total
	m.total = total
	m.window[m.n%len(m.window)] = d
	m.n++
	m.recent = m.recent*0.95 + float64(d)
}

func (m *monitor) rate() float64 {
	var sum int64
	for _, d := range m.window {
		sum += d
	}
	return float64(sum) / (float64(len(m.window)) * tick.Seconds())
}

// hardReady: may the path be checked again? While it carries real traffic the next check may come soon; a phone that only
// polls for messages must not cost anything.
func (m *monitor) hardReady(now time.Time) bool {
	if m.total-m.hardMark > 100_000 {
		m.hardPause = 0
	}
	return now.Sub(m.hardAt) > max(m.hardPause, 3*time.Second)
}

// hardDone: the path answered.
func (m *monitor) hardDone() {
	m.hardAt, m.hardMark = time.Now(), m.total
	m.hardPause = min(max(m.hardPause*2, 3*time.Second), time.Minute)
}

func (m *monitor) softDone() {
	if time.Since(m.softAt) > 15*time.Minute {
		m.softPause = 0
	}
	m.softAt = time.Now()
	m.softPause = min(max(m.softPause*5/2, 12*time.Second), 10*time.Minute)
	m.softNext = m.softAt.Add(m.softPause)
}

// touch marks activity and wakes the monitor.
func (s *Smart) touch() {
	s.lastUse.Store(s.ms())
	if s.parked.CompareAndSwap(true, false) {
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
}

func (s *Smart) loop(ctx context.Context) {
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if s.pause != nil && s.pause.IsPaused() {
			s.pause.WaitActiveContext(ctx)
			continue
		}
		if s.ms()-s.lastUse.Load() > idleAfter {
			s.parked.Store(true)
			if s.ms()-s.lastUse.Load() > idleAfter { // nothing slipped in between
				ticker.Stop()
				select {
				case <-ctx.Done():
					return
				case <-s.wake:
				}
				ticker.Reset(tick)
			}
			s.parked.Store(false)
			s.mu.Lock()
			s.mon.n, s.mon.total = 0, -1
			s.mu.Unlock()
			continue
		}
		s.watch(ctx)
	}
}

// watch looks at the user's own connections and decides whether something is worth a test.
func (s *Smart) watch(ctx context.Context) {
	now, clock := s.ms(), time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	p, m := s.active, &s.mon
	if p == nil {
		return
	}
	m.push(s.total(p))
	if s.options.Spread {
		s.learn()
		s.helpersSilent(now)
	}
	if r := m.rate(); m.n >= len(m.window) && (r > p.top || time.Since(p.topAt) > topAge) {
		p.top, p.topAt = r, time.Now()
	}
	waiting, silent, large, short, stream := 0, 0, 0, 0, false
	for t := range s.conns {
		rx := t.rx.Load()
		t.busy <<= 1
		if rx > t.seenRx {
			t.busy |= 1
		}
		t.seenRx = rx
		if t.p != p || t.udp {
			continue
		}
		if t.busy&0b111111 == 0 { // silent for 3 s: the burst is over
			if size := rx - t.markRx; size > 0 {
				t.burst, t.burstAt = size, now
			}
			t.markRx, t.markAt = rx, now
			if t.burst > 0 && now-t.burstAt < 12_000 { // finished, or cut off in the middle?
				silent++
				if t.burst >= 8_000 {
					large++
					if t.burst < healthy {
						short++
					}
				}
			}
		} else if rx-t.markRx >= healthy {
			if (rx-t.markRx)*1000/max(now-t.markAt, 1) >= slowRate {
				m.goodAt = clock
			}
			t.markRx, t.markAt = rx, now
		}
		if t.waiting(now) {
			waiting++
		}
		if bits.OnesCount8(t.busy) >= 6 {
			stream = true
		}
	}
	if m.checking || s.raceStop != nil {
		return
	}
	quiet := now - p.lastRx.Load()
	if clock.Sub(m.lossAt) > 15*time.Second {
		m.losses = 0
	}
	if clock.After(m.pinNext) && s.pinned() && !p.is(s.prefer) {
		m.pinNext = clock.Add(time.Minute)
		m.checking = true
		go s.checked(ctx, func() { s.toPinned(ctx, false) })
		return
	}
	switch {
	case (m.losses >= 2 || waiting+silent >= 2 && quiet >= 2500 || waiting+large >= 1 && quiet >= 4000) && m.hardReady(clock):
		m.checking = true
		go s.checked(ctx, func() { s.verify(ctx, p, waiting+short) })
	case stream && m.n >= len(m.window) && m.rate() < slowRate && clock.After(m.softNext):
		m.checking = true
		go s.checked(ctx, func() { s.compare(ctx, p, "slow") })
	case !m.fullNext.IsZero() && clock.After(m.fullNext) && m.total-m.fullMark > 500_000:
		m.checking = true
		go s.checked(ctx, func() { s.review(ctx) })
	}
}

func (s *Smart) checked(ctx context.Context, check func()) {
	check()
	s.mu.Lock()
	s.mon.checking = false
	s.mu.Unlock()
}

// late: opening a connection over p takes much longer than usual. Twice in a short time is reason enough for a check.
func (s *Smart) late(p *path) {
	s.mu.Lock()
	if p == s.active {
		s.mon.losses++
		s.mon.lossAt = time.Now()
	}
	s.mu.Unlock()
}

// failed: the connection could not be opened, or it ended although it still waited for an answer.
func (s *Smart) failed(p *path, to uint64, born int64) {
	s.late(p)
	s.mu.Lock()
	if p == s.active {
		if s.mon.bad == nil {
			s.mon.bad = map[uint64]miss{}
		}
		s.mon.bad[to] = miss{born, s.ms()}
	}
	s.mu.Unlock()
}

// hopeless: p answers our small check, but one website after the other came to nothing and none that was tried later
// worked. Whatever is wrong, this path is no use to the user. When the next one does no better it was not the path's
// fault, so the pause until the next such decision grows.
func (s *Smart) hopeless(p *path) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, now, clock := &s.mon, s.ms(), time.Now()
	for to, last := range m.bad {
		if last.born <= p.lastGood.Load() || now-last.at > 60_000 {
			delete(m.bad, to)
		}
	}
	if len(m.bad) < inARow || clock.Before(m.doubtNext) {
		return false
	}
	if clock.Sub(m.doubtNext) > time.Hour {
		m.doubtPause = 0
	}
	m.doubtPause = min(max(m.doubtPause*3, 2*time.Minute), 30*time.Minute)
	m.doubtNext = clock.Add(m.doubtPause)
	return true
}

func (s *Smart) isActive(p *path) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.active == p && s.raceStop == nil
}

// verify: requests hang or connections end without an answer. Is the path dead, or is it just a website (or a long poll)
// that takes its time?
func (s *Smart) verify(ctx context.Context, p *path, stuck int) {
	ctx, cancel := context.WithTimeout(ctx, 4500*time.Millisecond)
	defer cancel()
	type answer struct {
		p   *path
		err error
	}
	alts := distinct(s.alternates(p, false), 5)
	answers := make(chan answer, len(alts)+1)
	ask := func(q *path) {
		_, err := s.ping(ctx, q, true)
		answers <- answer{q, err}
	}
	s.mu.Lock()
	head := min(max(2*p.rtt+300*time.Millisecond, 700*time.Millisecond), 1200*time.Millisecond)
	s.mu.Unlock()
	go ask(p)
	others := time.NewTimer(head)
	patience := time.NewTimer(2 * time.Second)
	defer others.Stop()
	defer patience.Stop()
	pending, asked, over, why := 1, false, false, "dead"
	doubt := sync.OnceFunc(func() { // from here on the user has no connection that works, or a new one in a moment
		s.moving(1)
		context.AfterFunc(ctx, func() { s.moving(-1) })
	})
	var found []*path
	for {
		if over && len(found) > 0 {
			best := found[0]
			s.mu.Lock()
			for _, q := range found {
				if q.cost(s.prefer) < best.cost(s.prefer) {
					best = q
				}
			}
			s.mu.Unlock()
			if s.isActive(p) {
				s.bench(p)
				s.use(best, why, true, 0, 0)
				go s.rank(s.run, false)
			}
			return
		}
		if pending == 0 && asked || ctx.Err() != nil {
			if why == "stuck" { // nothing else works at all: better this one than none
				s.alright(p, stuck)
			} else if s.run.Err() == nil && s.isActive(p) {
				go s.race(s.run, "lost")
			}
			return
		}
		select {
		case a := <-answers:
			pending--
			if a.p == p {
				if a.err == nil {
					if !s.hopeless(p) {
						s.alright(p, stuck)
						return
					}
					why = "stuck"
				}
				over = true
				doubt()
				others.Reset(0)
			} else if a.err == nil {
				found = append(found, a.p)
			}
		case <-others.C:
			if !asked {
				asked = true
				for _, q := range alts {
					pending++
					go ask(q)
				}
			}
		case <-patience.C:
			over = true
			doubt()
		case <-ctx.Done():
		}
	}
}

// alright: the path answers. The waiting requests are nobody's fault, unless larger answers do not get through.
func (s *Smart) alright(p *path, stuck int) {
	now := s.ms()
	s.mu.Lock()
	for t := range s.conns {
		if t.p == p {
			t.burst = 0
			if t.waiting(now) {
				t.excused = t.askedAt.Load()
			}
		}
	}
	m := &s.mon
	m.losses = 0
	m.hardDone()
	choked := stuck >= 2 && m.recent >= 8_000 && time.Since(m.goodAt) > 5*time.Minute && time.Now().After(m.softNext)
	s.mu.Unlock()
	if choked {
		s.compare(s.run, p, "stuck")
	}
}

// compare downloads a little over the active path and, unless that goes well at once, over two others at the same time
// and next to the user's own traffic. When the phone's own connection is the slow part, all of them are slow and nothing
// changes.
func (s *Smart) compare(ctx context.Context, p *path, why string) {
	defer func() {
		s.mu.Lock()
		s.mon.softDone()
		s.mu.Unlock()
	}()
	if p.Probe == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, trialTime+solo)
	defer cancel()
	finished := make(chan *trial, 4)
	base, start := p.rx.Load(), time.Now()
	own := s.try(ctx, p, checkBytes, finished)
	trials := []*trial{own}
	left, joined := 1, false
	s.mu.Lock()
	prefer, recently := s.prefer, time.Since(s.since) < settle
	s.mu.Unlock()
	step := time.NewTicker(100 * time.Millisecond)
	defer step.Stop()
	var best *trial
	mine := 0.0 // seconds for testBytes on the active path, counting the user's own bytes too
	came, last := base, start
	var search chan struct{} // closed when verify is through
	defer func() {
		if search != nil {
			<-search
		}
	}()
	for {
		select {
		case t := <-finished:
			left--
			if t.err == nil {
				s.mu.Lock()
				t.p.alive, t.p.secs, t.p.guess, t.p.seen, t.p.misses = true, t.secs, false, time.Now(), 0
				t.p.measured(testBytes / t.secs)
				if t != own && (best == nil || t.p.cost(prefer) < best.p.cost(prefer)) {
					best = t
				}
				s.mu.Unlock()
			}
		case <-step.C:
		}
		elapsed := time.Since(start)
		got := own.got.Load() + p.rx.Load() - base
		sum := p.rx.Load()
		for _, t := range trials {
			sum += t.got.Load()
		}
		if sum > came {
			came, last = sum, time.Now()
		}
		if mine == 0 && own.got.Load() >= checkBytes/2 && got >= checkBytes {
			mine = s.scaled(p, elapsed, got)
			s.mu.Lock()
			p.secs, p.guess = mine, false
			if elapsed < 2*time.Second {
				s.mon.goodAt = time.Now()
			}
			s.mu.Unlock()
		}
		if !joined {
			if mine != 0 {
				return // healthy
			}
			if elapsed < solo && left > 0 {
				continue
			}
			joined, last = true, time.Now()
			for _, q := range distinct(s.alternates(p, false), 2) {
				if q.Probe != "" {
					trials = append(trials, s.try(ctx, q, checkBytes, finished))
					left++
				}
			}
			continue
		}
		if best != nil {
			cost, cur := best.secs+best.p.penalty(prefer), mine
			if cur == 0 {
				cur = s.scaled(p, elapsed, checkBytes) // at least this long
			}
			cur += p.penalty(prefer)
			if better(best.p, cost, p, cur) {
				speed := rate(got, elapsed)
				bad := mine == 0 && speed*1000 < deadRate
				if (bad || !recently) && s.isActive(p) {
					if bad {
						s.bench(p)
					}
					s.use(best.p, why, bad, speed, int(testBytes/best.secs/1000))
				}
				return
			}
			if mine != 0 {
				return
			}
		} else if mine != 0 && elapsed.Seconds() > solo.Seconds()+mine {
			return // whoever is not there by now is not faster
		} else if search == nil && time.Since(last) > 3*solo/2 { // not slow but gone, and the others with it: ask all paths
			search = make(chan struct{})
			go func() {
				s.verify(s.run, p, 0)
				close(search)
			}()
		} else if search != nil && !s.isActive(p) {
			return
		}
		if ctx.Err() != nil || left == 0 {
			if best == nil && mine == 0 && got < 4_000 && s.run.Err() == nil && s.isActive(p) {
				go s.race(s.run, "lost")
			}
			return
		}
	}
}

// trial is one test download.
type trial struct {
	p      *path
	start  time.Time
	got    atomic.Int64
	secs   float64
	err    error
	cancel context.CancelFunc
}

func (s *Smart) try(ctx context.Context, p *path, n int64, finished chan<- *trial) *trial {
	ctx, cancel := context.WithTimeout(ctx, trialTime)
	t := &trial{p: p, start: time.Now(), cancel: cancel}
	go func() {
		t.secs, t.err = s.download(ctx, p, n, &t.got)
		cancel()
		finished <- t
	}()
	return t
}

// better: is moving from cur to q worth it? A change of country must bring more, websites notice it.
func better(q *path, cost float64, cur *path, curCost float64) bool {
	factor := 1.5
	if q.Site != cur.Site {
		factor = 1.8
	}
	return curCost >= cost*factor && curCost-cost >= 0.4
}

// review: now and then while the VPN is in use, see whether another path became clearly better.
func (s *Smart) review(ctx context.Context) {
	s.everyone(ctx, 3*time.Second)
	s.rank(ctx, false)
}

var errLate = errors.New("no answer in time")

// everyone asks all paths, a few at a time (gentle.go), and waits until each has answered or time is up. The first answer tells how slow the
// line is at the moment: when even the best path takes a second, the others get more time.
func (s *Smart) everyone(ctx context.Context, limit time.Duration) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	done := make(chan time.Duration, len(s.paths))
	for i, p := range s.turns("", "") {
		go func() {
			var rtt time.Duration
			if myTurn(ctx, i) {
				rtt, _ = s.ping(ctx, p, false)
			}
			done <- rtt
		}()
	}
	limit += lastTurn(len(s.paths))
	start, first := time.Now(), true
	late := time.NewTimer(limit)
	defer late.Stop()
	for left := len(s.paths); left > 0; {
		select {
		case rtt := <-done:
			left--
			if rtt > 0 && first {
				first = false
				if more := min(5*rtt+time.Second, measurePing) + lastTurn(len(s.paths)); more > limit {
					late.Reset(time.Until(start.Add(more)))
				}
			}
		case <-late.C:
			cancel(errLate)
		}
	}
}

// race finds a working path as fast as possible, uses it, and then looks for the best one.
func (s *Smart) race(parent context.Context, why string) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	s.mu.Lock()
	if s.raceStop != nil {
		s.raceStop()
	}
	s.raceGen++
	gen := s.raceGen
	s.raceStop = cancel
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if s.raceGen == gen {
			s.raceStop = nil
		}
		s.mu.Unlock()
	}()
	if why == "prefer" { // the user is waiting for the path that was just chosen
		s.moves(func() { s.toPinned(ctx, true) })
		s.mu.Lock()
		there := s.pinned() && s.active != nil && s.active.is(s.prefer)
		s.mu.Unlock()
		if there {
			return
		}
	}
	if why == "manual" || why == "prefer" {
		s.everyone(ctx, 2500*time.Millisecond)
	}
	if s.current() == nil || why == "lost" || why == "network" || why == "start" {
		s.lose(why)
		pause := time.Second / 2
		for {
			if p := s.first(ctx); p != nil {
				s.use(p, "first", true, 0, 0)
				break
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(pause):
			}
			pause = min(pause*2, 15*time.Second)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(900*time.Millisecond + lastTurn(len(s.paths))): // let the others answer too
		}
	}
	if why != "prefer" {
		s.toPinned(ctx, why == "manual")
	}
	s.rank(ctx, true)
}

func (s *Smart) current() *path {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.active
}

// first: ask all paths, a few at a time, and take the first answer. The path that was best last time gets a short head start, a last-resort
// path a handicap. A path that the user chose is worth a longer wait.
func (s *Smart) first(ctx context.Context) *path {
	saved, reserve := s.loadState()
	s.mu.Lock()
	prefer, chosen := s.prefer, false
	if s.pinned() {
		for _, p := range s.paths {
			if p.is(prefer) {
				saved, chosen = p.Tag, true
				break
			}
		}
	}
	s.likely = nil
	for _, p := range s.paths {
		if p.Tag == saved && s.active == nil {
			s.likely = p
		}
	}
	s.mu.Unlock()
	type answer struct {
		p   *path
		err error
	}
	answers := make(chan answer, len(s.paths))
	pctx, cancel := context.WithTimeout(ctx, 7*time.Second)
	for i, p := range s.turns(saved, reserve) {
		go func() {
			err := context.Canceled
			if myTurn(pctx, i) {
				_, err = s.ping(pctx, p, false)
			}
			answers <- answer{p, err}
		}()
	}
	var best *path
	var until <-chan time.Time
	for left := len(s.paths); left > 0; {
		select {
		case a := <-answers:
			left--
			if a.err != nil {
				continue
			}
			if a.p.is(prefer) || !chosen && a.p.penalty(prefer) == 0 && (saved == "" || a.p.Tag == saved) {
				go s.drain(cancel, left, func() { <-answers })
				return a.p
			}
			if best == nil || a.p.penalty(prefer) < best.penalty(prefer) {
				wait := 250 * time.Millisecond
				if chosen {
					wait = 1500 * time.Millisecond
				} else if a.p.penalty(prefer) > 0 {
					wait = 300 * time.Millisecond
				}
				best, until = a.p, time.After(wait)
			}
		case <-until:
			go s.drain(cancel, left, func() { <-answers })
			return best
		case <-ctx.Done():
			cancel()
			return nil
		}
	}
	cancel()
	return best
}

func (s *Smart) drain(cancel context.CancelFunc, n int, next func()) {
	for ; n > 0; n-- {
		next()
	}
	cancel()
}

// trials downloads testBytes over every path of the list and stores how long that took. Usually two run at a time; one
// that crawls does not hold up the others, and is stopped as soon as it cannot win any more.
func (s *Smart) trials(ctx context.Context, list []*path, prefer string) bool {
	finished := make(chan *trial, len(list))
	running := map[*trial]bool{}
	step := time.NewTicker(50 * time.Millisecond)
	defer step.Stop()
	best := 0.0
	for next := 0; next < len(list) || len(running) > 0; {
		busy := 0
		for t := range running {
			if time.Since(t.start) < 1500*time.Millisecond {
				busy++
			}
		}
		if next < len(list) && busy < 2 {
			running[s.try(ctx, list[next], testBytes, finished)] = true
			next++
			continue
		}
		select {
		case t := <-finished:
			delete(running, t)
			if ctx.Err() != nil {
				break
			}
			s.mu.Lock()
			if t.err == nil {
				t.p.alive, t.p.secs, t.p.guess, t.p.seen, t.p.benchFor, t.p.misses = true, t.secs, false, time.Now(), 0, 0
				t.p.measured(testBytes / t.secs)
				if c := t.p.cost(prefer); best == 0 || c < best {
					best = c
				}
			} else { // failed or stopped: an estimate, never a good one
				n := float64(max(t.got.Load(), 2_000))
				t.p.secs = min(max(time.Since(t.start).Seconds()*testBytes/n, best+1, 3), 60)
				t.p.guess = true
				t.p.measured(float64(t.got.Load()) / max(time.Since(t.start).Seconds(), 0.1))
			}
			s.mu.Unlock()
		case <-step.C:
			for t := range running {
				if best > 0 && time.Since(t.start).Seconds()+t.p.penalty(prefer) > best+0.3 {
					t.cancel()
				}
			}
		}
	}
	return ctx.Err() == nil
}

// rank compares real downloads, one path of each class, two at a time, and moves to the best. Without force the
// current path keeps its place unless another one is clearly better.
func (s *Smart) rank(ctx context.Context, force bool) {
	s.mu.Lock()
	prefer := s.prefer
	var list []*path
	for _, p := range s.paths {
		if p.Probe != "" && (p == s.active || p.alive && time.Now().After(p.benched)) {
			list = append(list, p)
		}
	}
	guess := func(p *path) float64 { return 1.2 + 6*p.rtt.Seconds() + p.penalty(prefer) }
	sort.SliceStable(list, func(i, j int) bool { return guess(list[i]) < guess(list[j]) })
	if a := s.active; a != nil { // the active path stands for its class
		for i, p := range list {
			if p == a {
				list = append([]*path{a}, append(append([]*path{}, list[:i]...), list[i+1:]...)...)
				break
			}
		}
	}
	list = distinct(list, 6)
	s.mu.Unlock()
	if len(list) > 1 && !s.trials(ctx, list, prefer) {
		return
	}
	s.mu.Lock()
	m := &s.mon
	if force {
		m.fullPause = 0
	}
	m.fullPause = min(max(m.fullPause*3, 5*time.Minute), 30*time.Minute)
	m.fullNext, m.fullMark = time.Now().Add(m.fullPause), m.total
	cur, best := s.active, (*path)(nil)
	for _, p := range list {
		if p.secs > 0 && (best == nil || p.cost(prefer) < best.cost(prefer)) {
			best = p
		}
	}
	change := best != nil && best != cur && best.secs < 30
	if change && force && cur != nil && cur.secs > 0 && !s.pinned() { // the user has just begun: a little faster is no reason to move
		change = cur.cost(prefer) >= best.cost(prefer)*1.2
	}
	if change && !force && cur != nil {
		change = cur.secs > 0 && better(best, best.cost(prefer), cur, cur.cost(prefer)) && time.Since(s.since) > settle
	}
	var oldRate, newRate int
	if change {
		if cur != nil && cur.secs > 0 {
			oldRate = int(testBytes / cur.secs / 1000)
		}
		newRate = int(testBytes / best.secs / 1000)
	}
	s.mu.Unlock()
	if change {
		s.use(best, "faster", false, oldRate, newRate)
	}
	if p := s.current(); p != nil {
		s.saveState(p.Tag, s.reserve())
	}
}
