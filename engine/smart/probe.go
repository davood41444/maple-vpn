package smart

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"sync/atomic"
	"time"

	E "github.com/sagernet/sing/common/exceptions"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
)

// get asks host through p and copies the answer's body into sink (nil = only the header matters).
func (s *Smart) get(ctx context.Context, p *path, host, uri string, sink *atomic.Int64) error {
	conn, err := p.out.DialContext(ctx, N.NetworkTCP, M.ParseSocksaddr(host))
	if err != nil {
		return err
	}
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	name := M.ParseSocksaddr(host).AddrString()
	if _, err = fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: %s\r\nUser-Agent: Mozilla/5.0\r\nConnection: close\r\n\r\n", uri, name); err != nil {
		return err
	}
	r := bufio.NewReaderSize(conn, 16<<10)
	resp, err := http.ReadResponse(r, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	s.probed.Add(4_000)
	if sink == nil {
		return nil
	}
	if resp.StatusCode != http.StatusOK {
		return E.New("status ", resp.StatusCode)
	}
	block := make([]byte, 16<<10)
	for {
		n, err := resp.Body.Read(block)
		sink.Add(int64(n))
		s.probed.Add(int64(n))
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// ping: does p answer, and how fast. It asks our own responder at the exit and, a little later, a public one, so that
// a stopped responder never makes a good path look dead. internet skips our own: is the exit itself online?
func (s *Smart) ping(parent context.Context, p *path, internet bool) (time.Duration, error) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	type target struct {
		host, uri string
		after     time.Duration
	}
	var targets []target
	if p.Probe != "" && !internet {
		targets = append(targets, target{p.Probe, "/ping", 0}, target{s.options.PingHosts[0], "/generate_204", 1200 * time.Millisecond})
	} else {
		for i, h := range s.options.PingHosts {
			targets = append(targets, target{h, "/generate_204", time.Duration(i) * 700 * time.Millisecond})
		}
	}
	type result struct {
		rtt time.Duration
		err error
	}
	results := make(chan result, len(targets))
	for _, t := range targets {
		go func() {
			if t.after > 0 {
				select {
				case <-time.After(t.after):
				case <-ctx.Done():
					results <- result{err: ctx.Err()}
					return
				}
			}
			start := time.Now()
			err := s.get(ctx, p, t.host, t.uri, nil)
			results <- result{time.Since(start), err}
		}()
	}
	var err error
	for range targets {
		r := <-results
		if r.err == nil {
			s.mu.Lock()
			p.alive, p.rtt, p.seen, p.misses = true, r.rtt, time.Now(), 0
			s.mu.Unlock()
			return r.rtt, nil
		}
		err = r.err
	}
	if context.Cause(parent) != context.Canceled { // canceled: nobody waited for the answer
		s.mu.Lock()
		p.alive, p.seen = false, time.Now()
		s.miss(p)
		s.mu.Unlock()
	}
	return 0, err
}

// miss counts tests without an answer. One proves little: on a slow or busy line a good path may need longer than we wait.
// It counts only when another path did answer, so that a line that was gone does not close anything. Call with s.mu held.
func (s *Smart) miss(p *path) {
	if time.Since(p.missAt) < missGap {
		return
	}
	for _, q := range s.paths {
		if q.alive && time.Since(q.seen) < 10*time.Second {
			p.misses++
			p.missAt = time.Now()
			return
		}
	}
}

// download measures p with n bytes from the responder at its exit; the result is scaled to testBytes.
func (s *Smart) download(ctx context.Context, p *path, n int64, got *atomic.Int64) (secs float64, err error) {
	start := time.Now()
	if err = s.get(ctx, p, p.Probe, fmt.Sprintf("/d/%d", n), got); err != nil {
		return 0, err
	}
	if got.Load() < n {
		return 0, io.ErrUnexpectedEOF
	}
	return s.scaled(p, time.Since(start), n), nil
}

// scaled: how long testBytes would have taken when n bytes took this long.
func (s *Smart) scaled(p *path, total time.Duration, n int64) float64 {
	s.mu.Lock()
	wait := min(p.rtt, total*4/5).Seconds()
	s.mu.Unlock()
	return wait + (total.Seconds()-wait)*testBytes/float64(n)
}

func rate(bytes int64, elapsed time.Duration) int { // KB/s
	if elapsed <= 0 {
		return 0
	}
	return int(float64(bytes) / elapsed.Seconds() / 1000)
}
