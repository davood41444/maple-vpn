package smart

import (
	"context"
	"hash/maphash"
	"io"
	"net"
	"sync/atomic"

	"github.com/sagernet/sing/common/buf"
	"github.com/sagernet/sing/common/bufio"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
)

// tracked is one connection of the user. No addresses are kept, only when it last asked and was answered.
type tracked struct {
	p      *path
	closer io.Closer
	udp    bool
	to     uint64 // tells destinations apart, see alias
	born   int64  // ms

	rx, lastWrite     atomic.Int64
	askedAt, askedLen atomic.Int64 // first request that is still unanswered, and how much was sent since

	// used by the monitor only
	seenRx  int64
	busy    uint8 // one bit per tick: did it receive something
	markRx  int64 // the current burst of data started here
	markAt  int64
	burst   int64 // size and end of the last finished burst
	burstAt int64
	excused int64 // askedAt of a request that a check already found harmless (long polls)
}

var seed = maphash.MakeSeed()

// alias is a number that stands for a website until the app is closed. It cannot be turned back into a name.
func alias(destination M.Socksaddr) uint64 { return maphash.String(seed, destination.AddrString()) }

func (s *Smart) add(t *tracked) {
	s.mu.Lock()
	s.conns[t] = struct{}{}
	s.mu.Unlock()
}

func (s *Smart) remove(t *tracked) {
	s.mu.Lock()
	delete(s.conns, t)
	s.mu.Unlock()
}

func (s *Smart) onRead(t *tracked, n int64) {
	if t.askedAt.Swap(0) != 0 && t.rx.Load() > 0 && t.p.lastGood.Load() < t.born {
		t.p.lastGood.Store(t.born) // more than the first answer: not only the greeting got through
	}
	t.rx.Add(n)
	t.p.rx.Add(n)
	t.p.lastRx.Store(s.ms())
	s.touch()
}

func (s *Smart) onWrite(t *tracked, n int64) {
	t.p.tx.Add(n)
	now := s.ms()
	if t.askedAt.Load() == 0 {
		t.askedLen.Store(n)
		t.askedAt.Store(max(now, 1))
	} else {
		t.askedLen.Add(n)
	}
	t.lastWrite.Store(now)
	s.touch()
}

// waiting: a request has been out for too long without any answer.
func (t *tracked) waiting(now int64) bool {
	at := t.askedAt.Load()
	if at == 0 || at == t.excused || t.udp {
		return false
	}
	if t.askedLen.Load() <= 32_000 {
		return now-at >= answerTime
	}
	return now-t.lastWrite.Load() >= 2*answerTime // an upload: it only counts once it stops moving
}

// cut: it ended although a request was still unanswered, so either its owner gave up or the path does not let it through.
// The goodbye of TLS is no request; it is short.
func (t *tracked) cut() bool {
	return !t.udp && t.askedAt.Load() != 0 && (t.rx.Load() == 0 || t.askedLen.Load() >= 200)
}

type trackedConn struct {
	*bufio.CounterConn
	s      *Smart
	t      *tracked
	cancel context.CancelFunc
	closed atomic.Bool
}

func (s *Smart) track(conn net.Conn, p *path, destination M.Socksaddr, udp bool, cancel context.CancelFunc) net.Conn {
	t := &tracked{p: p, closer: conn, udp: udp, to: alias(destination), born: s.ms()}
	c := &trackedConn{s: s, t: t, cancel: cancel, CounterConn: bufio.NewCounterConn(conn,
		[]N.CountFunc{func(n int64) { s.onRead(t, n) }}, []N.CountFunc{func(n int64) { s.onWrite(t, n) }})}
	s.add(t)
	return c
}

func (c *trackedConn) Close() error {
	if c.closed.CompareAndSwap(false, true) {
		c.s.remove(c.t)
		if c.t.cut() {
			c.s.failed(c.t.p, c.t.to, c.t.born)
		}
		if c.cancel != nil {
			defer c.cancel()
		}
	}
	return c.CounterConn.Close()
}

func (c *trackedConn) Upstream() any           { return c.CounterConn }
func (c *trackedConn) ReaderReplaceable() bool { return true }
func (c *trackedConn) WriterReplaceable() bool { return true }

type trackedPacketConn struct {
	N.NetPacketConn
	s *Smart
	t *tracked
}

func (s *Smart) trackPacket(conn net.PacketConn, p *path) net.PacketConn {
	t := &tracked{p: p, closer: conn, udp: true}
	s.add(t)
	return &trackedPacketConn{bufio.NewPacketConn(conn), s, t}
}

func (c *trackedPacketConn) Close() error {
	c.s.remove(c.t)
	return c.NetPacketConn.Close()
}

func (c *trackedPacketConn) Upstream() any { return c.NetPacketConn }

func (c *trackedPacketConn) ReadPacket(b *buf.Buffer) (M.Socksaddr, error) {
	d, err := c.NetPacketConn.ReadPacket(b)
	if err == nil {
		c.s.onRead(c.t, int64(b.Len()))
	}
	return d, err
}

func (c *trackedPacketConn) WritePacket(b *buf.Buffer, d M.Socksaddr) error {
	n := int64(b.Len())
	err := c.NetPacketConn.WritePacket(b, d)
	if err == nil {
		c.s.onWrite(c.t, n)
	}
	return err
}

func (c *trackedPacketConn) ReadFrom(b []byte) (int, net.Addr, error) {
	n, a, err := c.NetPacketConn.ReadFrom(b)
	if err == nil {
		c.s.onRead(c.t, int64(n))
	}
	return n, a, err
}

func (c *trackedPacketConn) WriteTo(b []byte, a net.Addr) (int, error) {
	n, err := c.NetPacketConn.WriteTo(b, a)
	if err == nil {
		c.s.onWrite(c.t, int64(n))
	}
	return n, err
}
