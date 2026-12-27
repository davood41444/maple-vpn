package dnsline

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/binary"
	"errors"
	mrand "math/rand/v2"
	"net"
	"slices"
	"sort"
	"sync"
	"time"

	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"

	"github.com/xtaci/kcp-go/v5"
	"www.bamsoftware.com/git/dnstt.git/dns"
	"www.bamsoftware.com/git/dnstt.git/turbotunnel"
)

const (
	pollFirst  = 500 * time.Millisecond // an empty question after so much silence, later and later
	pollLast   = 10 * time.Second
	pollEager  = 8 * time.Second // after the last data the empty questions keep coming quickly: an answer may have been lost
	aheadMin   = 3               // questions under way while data is coming: the server can only send in an answer
	aheadMax   = 24
	twiceBelow = 8                     // so few under way: a packet goes through two servers when the first is not reliable
	queryGap   = 10 * time.Millisecond // between two questions to one server: they cut off who asks too fast
	answerTime = 4 * time.Second       // then a question counts as lost
	smallTalk  = 90                    // packets up to this size are receipts and signs of life, not data
	doubtTime  = 2 * time.Second       // a server that has been silent for so long gets hardly any questions
	restTime   = 30 * time.Second      // for a server that loses most questions while others do better
	nameMax    = 255
)

var base32Text = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)

// resolver is one DNS server that passes our questions on.
type resolver struct {
	addr  M.Socksaddr
	conn  net.Conn
	took  time.Duration        // of the test
	asked map[uint16]time.Time // still without an answer
	score float64              // share of the answered questions lately
	rest  time.Time
	heard time.Time // last answer
	gone  bool      // replaced
}

// line sends the packets of a session inside of DNS questions and takes them out of the answers. Because every question
// carries the number of the client, the questions of one session may go through different servers.
type line struct {
	*turbotunnel.QueuePacketConn
	id     turbotunnel.ClientID
	domain dns.Name
	more   chan struct{} // room for an empty question, which lets the server send
	ctx    context.Context

	mu      sync.Mutex
	servers []*resolver
	heard   time.Time // last answer of our own server
	data    time.Time // last packet in or out
	ahead   float64   // questions that should be under way while data is coming
	good    int       // answers and losses since the last look
	lost    int
	unheard int // questions since the last answer
}

func newLine(ctx context.Context, domain dns.Name, servers []*resolver) *line {
	id := turbotunnel.NewClientID()
	l := &line{QueuePacketConn: turbotunnel.NewQueuePacketConn(id, 0), id: id, domain: domain,
		more: make(chan struct{}, aheadMax), ctx: ctx, heard: time.Now(), ahead: aheadMin}
	l.add(servers)
	go l.send()
	go l.sweep()
	context.AfterFunc(ctx, func() { l.Close() })
	return l
}

// add gives the session more servers. When there are too many the worst have to go.
func (l *line) add(servers []*resolver) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, r := range servers {
		r.asked, r.score, r.heard = map[uint16]time.Time{}, 1, time.Now()
		l.servers = slices.DeleteFunc(l.servers, func(old *resolver) bool { // it answers again
			if old.addr == r.addr {
				old.gone = true
				old.conn.Close()
			}
			return old.gone
		})
		l.servers = append(l.servers, r)
		go l.receive(r)
		context.AfterFunc(l.ctx, func() { r.conn.Close() })
	}
	now := time.Now()
	sort.SliceStable(l.servers, func(i, j int) bool { return l.servers[i].weight(now) > l.servers[j].weight(now) })
	for len(l.servers) > serverMax {
		last := l.servers[len(l.servers)-1]
		last.gone = true
		last.conn.Close()
		l.servers = l.servers[:len(l.servers)-1]
	}
}

// known are the servers that need not be tested again.
func (l *line) known() map[M.Socksaddr]bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	known, now := map[M.Socksaddr]bool{}, time.Now()
	for _, r := range l.servers {
		if now.Sub(r.heard) < 2*doubtTime || len(r.asked) == 0 {
			known[r.addr] = true
		}
	}
	return known
}

// capacity is the size of a packet that fits in the name of a question of at most size bytes.
func capacity(domain dns.Name, size int) int {
	size-- // the end of the name
	for _, label := range domain {
		size -= len(label) + 1
	}
	return size*63/64*5/8 - 8 - 1 - 3 - 1 // number of the client, padding with its length, length of the packet
}

// question packs p, or nothing, into a question. Random bytes keep the servers from answering out of their memory; fill
// adds more of them until the name has about that length, for tests.
func question(id turbotunnel.ClientID, domain dns.Name, p []byte, fill int) (uint16, []byte, error) {
	if len(p) >= 224 {
		return 0, nil, errors.New("packet too long")
	}
	data := append([]byte{}, id[:]...)
	pad := func(n int) {
		data = append(data, byte(224+n))
		data = append(data, make([]byte, n)...)
		rand.Read(data[len(data)-n:])
	}
	if len(p) > 0 {
		pad(3)
		data = append(append(data, byte(len(p))), p...)
	} else {
		pad(8)
		for left := fill - (len(data)); left > 1; left = fill - len(data) {
			pad(min(left-1, 31))
		}
	}
	text := make([]byte, base32Text.EncodedLen(len(data)))
	base32Text.Encode(text, data)
	var labels [][]byte
	for len(text) > 0 {
		n := min(len(text), 63)
		labels, text = append(labels, text[:n]), text[n:]
	}
	name, err := dns.NewName(append(labels, domain...))
	if err != nil {
		return 0, nil, err
	}
	number := uint16(mrand.Uint32())
	message := &dns.Message{
		ID: number, Flags: 0x0100, // recursion wanted
		Question:   []dns.Question{{Name: name, Type: dns.RRTypeTXT, Class: dns.ClassIN}},
		Additional: []dns.RR{{Name: dns.Name{}, Type: dns.RRTypeOPT, Class: 4096, Data: []byte{}}}, // long answers are welcome
	}
	raw, err := message.WireFormat()
	return number, raw, err
}

// answer returns what our server has put into an answer. ok = false: it is not from our server. An answer with nothing in
// it is a good one too. cut: the DNS server does not pass long answers on.
func answer(raw []byte, domain dns.Name) (number uint16, packets [][]byte, cut, ok bool) {
	m, err := dns.MessageFromWireFormat(raw)
	if err != nil || m.Flags&0x8000 == 0 {
		return 0, nil, false, false
	}
	if m.Flags&0x0200 != 0 {
		return m.ID, nil, true, false
	}
	if m.Flags&0x000f != dns.RcodeNoError || len(m.Answer) != 1 || m.Answer[0].Type != dns.RRTypeTXT {
		return m.ID, nil, false, false
	}
	if _, ours := m.Answer[0].Name.TrimSuffix(domain); !ours {
		return m.ID, nil, false, false
	}
	data, err := dns.DecodeRDataTXT(m.Answer[0].Data)
	for err == nil && len(data) > 0 { // packets with their lengths, and nothing else: censors answer with inventions
		if len(data) < 2 {
			return m.ID, nil, false, false
		}
		size := int(binary.BigEndian.Uint16(data))
		if data = data[2:]; size < kcp.IKCP_OVERHEAD || size > len(data) {
			return m.ID, nil, false, false
		}
		packets, data = append(packets, data[:size]), data[size:]
	}
	return m.ID, packets, false, err == nil
}

func (l *line) receive(r *resolver) {
	buf := make([]byte, 4096)
	for {
		n, err := r.conn.Read(buf)
		if err != nil {
			l.mu.Lock()
			gone := r.gone
			l.mu.Unlock()
			if gone || l.ctx.Err() != nil {
				return
			}
			// "port unreachable" comes back as an error here, and the socket goes on working
			select {
			case <-l.ctx.Done():
				return
			case <-time.After(500 * time.Millisecond):
			}
			continue
		}
		number, packets, cut, ok := answer(buf[:n], l.domain)
		ask := 0
		l.mu.Lock()
		_, known := r.asked[number]
		delete(r.asked, number)
		switch {
		case !known: // late, twice or forged
		case ok:
			r.score = r.score*.9 + .1
			l.heard = time.Now()
			r.heard = l.heard
			l.unheard = 0
			l.good++
			if len(packets) > 0 {
				if slices.ContainsFunc(packets, func(p []byte) bool { return len(p) > smallTalk }) {
					l.data = l.heard
				}
				l.ahead = min(l.ahead+.5, aheadMax)
				ask = max(1, int(l.ahead)-l.underWay(l.heard)-len(l.more))
			}
		case cut:
			r.score, r.rest = 0, time.Now().Add(10*time.Minute)
		default:
			r.score *= .9
		}
		l.mu.Unlock()
		if !ok {
			continue
		}
		for _, p := range packets {
			l.QueueIncoming(p, turbotunnel.DummyAddr{})
		}
		for range ask { // there may be more
			select {
			case l.more <- struct{}{}:
			default:
			}
		}
	}
}

// sweep counts the lost questions.
func (l *line) sweep() {
	for {
		select {
		case <-l.ctx.Done():
			return
		case <-time.After(time.Second):
		}
		now, best := time.Now(), 0.
		l.mu.Lock()
		for _, r := range l.servers {
			for n, at := range r.asked {
				if now.Sub(at) > answerTime {
					delete(r.asked, n)
					l.lost++
					r.score *= .9
				}
			}
			best = max(best, r.score)
		}
		if l.lost > l.good { // too many at once
			l.ahead = max(l.ahead*.7, aheadMin)
		}
		l.good, l.lost = 0, 0
		for _, r := range l.servers {
			if r.score < best/3 && now.After(r.rest) {
				r.rest, r.score = now.Add(restTime), best/2 // another chance after that
			}
		}
		l.mu.Unlock()
	}
}

// underWay counts the questions that may still be answered.
func (l *line) underWay(now time.Time) (n int) {
	for _, r := range l.servers {
		for _, at := range r.asked {
			if now.Sub(at) < doubtTime {
				n++
			}
		}
	}
	return
}

// weight: how often a server is asked compared to others.
func (r *resolver) weight(now time.Time) float64 {
	w := r.score*r.score*r.score*r.score + .005
	if now.Sub(r.heard) > doubtTime {
		for _, at := range r.asked {
			if now.Sub(at) > doubtTime {
				return w * .01
			}
		}
	}
	return w
}

// pick chooses a server for the next question, good ones more often.
func (l *line) pick() *resolver {
	now, sum := time.Now(), 0.
	var ready []*resolver
	for _, r := range l.servers {
		if now.After(r.rest) {
			ready = append(ready, r)
			sum += r.weight(now)
		}
	}
	if len(ready) == 0 {
		return l.servers[mrand.IntN(len(l.servers))]
	}
	at := mrand.Float64() * sum
	for _, r := range ready {
		if at -= r.weight(now); at <= 0 {
			return r
		}
	}
	return ready[0]
}

func (l *line) send() {
	outgoing := l.OutgoingQueue(turbotunnel.DummyAddr{})
	wait := pollFirst
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		var p []byte
		select {
		case p = <-outgoing: // real data first
		default:
			select {
			case p = <-outgoing:
			case <-l.more:
			case <-timer.C:
				l.mu.Lock()
				if time.Since(l.data) > pollEager {
					wait = min(wait*2, pollLast)
				}
				l.mu.Unlock()
				timer.Reset(wait)
				l.ask(nil)
				continue
			case <-l.ctx.Done():
				return
			}
		}
		if len(p) > 0 { // this question also lets the server send
			select {
			case <-l.more:
			default:
			}
		}
		wait = pollFirst
		timer.Reset(wait)
		l.ask(p)
		l.mu.Lock()
		gap := queryGap / time.Duration(len(l.servers))
		l.mu.Unlock()
		time.Sleep(gap)
	}
}

func (l *line) ask(p []byte) {
	first := l.askOne(p, nil)
	if len(p) == 0 || first == nil {
		return
	}
	l.mu.Lock()
	twice := first.score < .85 && l.underWay(time.Now()) < twiceBelow
	l.mu.Unlock()
	if twice {
		l.askOne(p, first)
	}
}

// askOne sends one question, through another server than the given one if there is another.
func (l *line) askOne(p []byte, not *resolver) *resolver {
	number, raw, err := question(l.id, l.domain, p, 0)
	if err != nil {
		return nil
	}
	l.mu.Lock()
	r := l.pick()
	for range 4 {
		if r == not {
			r = l.pick()
		}
	}
	r.asked[number] = time.Now()
	l.unheard++
	if len(p) > smallTalk {
		l.data = time.Now()
	}
	l.mu.Unlock()
	r.conn.Write(raw)
	return r
}

// silence is the time without any answer, 0 when nothing much has been asked.
func (l *line) silence() time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.unheard < 3 {
		return 0
	}
	return time.Since(l.heard)
}

// try asks our own server something through a DNS server, with a name of the given length.
func try(ctx context.Context, d N.Dialer, addr M.Socksaddr, domain dns.Name, size int) (*resolver, error) {
	conn, err := d.DialContext(ctx, N.NetworkUDP, addr)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { conn.SetDeadline(time.Now()) })
	begin := time.Now()
	numbers := map[uint16]bool{}
	send := func() error {
		// as long as the longest question of a session
		number, raw, err := question(turbotunnel.NewClientID(), domain, nil, capacity(domain, size)+8+1+3+1)
		if err == nil {
			numbers[number] = true
			_, err = conn.Write(raw)
		}
		return err
	}
	if err = send(); err == nil {
		again := time.AfterFunc(1500*time.Millisecond, func() { conn.SetReadDeadline(time.Now()) })
		defer again.Stop()
		buf := make([]byte, 4096)
		for {
			var n int
			n, err = conn.Read(buf)
			if err != nil {
				if ctx.Err() != nil || len(numbers) > 1 {
					break
				}
				conn.SetReadDeadline(time.Time{}) // the first one was lost, once more
				if err = send(); err != nil {
					break
				}
				continue
			}
			if number, _, _, ok := answer(buf[:n], domain); numbers[number] {
				if ok && stop() {
					conn.SetDeadline(time.Time{})
					return &resolver{addr: addr, conn: conn, took: time.Since(begin)}, nil
				}
				err = errors.New("another answer")
				break
			}
		}
	}
	stop()
	conn.Close()
	if err == nil {
		err = errors.New("no answer")
	}
	return nil, err
}
