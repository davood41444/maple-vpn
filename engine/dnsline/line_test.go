package dnsline

import (
	"bytes"
	"context"
	"encoding/binary"
	"net"
	"testing"
	"time"

	M "github.com/sagernet/sing/common/metadata"

	"www.bamsoftware.com/git/dnstt.git/dns"
	"www.bamsoftware.com/git/dnstt.git/turbotunnel"
)

var zone, _ = dns.ParseName("t.example.com")

func TestQuestion(t *testing.T) {
	for _, size := range []int{nameMax, shortName} {
		full := bytes.Repeat([]byte{7}, capacity(zone, size))
		for _, p := range [][]byte{nil, full[:1], full} {
			_, raw, err := question(turbotunnel.NewClientID(), zone, p, 0)
			if err != nil {
				t.Fatal(size, len(p), err)
			}
			if name := len(raw) - 12 - 4 - 11; name > size {
				t.Errorf("a packet of %d bytes makes a name of %d, more than %d", len(p), name, size)
			}
		}
		_, raw, err := question(turbotunnel.NewClientID(), zone, nil, len(full)+13)
		if name := len(raw) - 12 - 4 - 11; err != nil || name > size || name < size-6 {
			t.Errorf("the test for names of %d bytes uses %d, %v", size, name, err)
		}
	}
}

func reply(t *testing.T, raw []byte, flags uint16, text []byte) []byte {
	q, err := dns.MessageFromWireFormat(raw)
	if err != nil {
		t.Fatal(err)
	}
	m := &dns.Message{ID: q.ID, Flags: flags, Question: q.Question}
	if text != nil {
		m.Answer = []dns.RR{{Name: q.Question[0].Name, Type: dns.RRTypeTXT, Class: 1, TTL: 60, Data: dns.EncodeRDataTXT(text)}}
	}
	out, err := m.WireFormat()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestAnswer(t *testing.T) {
	number, raw, _ := question(turbotunnel.NewClientID(), zone, nil, 0)
	packet := bytes.Repeat([]byte{9}, 40)
	framed := append(binary.BigEndian.AppendUint16(nil, 40), packet...)
	other, _ := dns.ParseName("t.example.org")
	for name, c := range map[string]struct {
		raw     []byte
		zone    dns.Name
		packets int
		cut, ok bool
	}{
		"empty":        {reply(t, raw, 0x8180, []byte{}), zone, 0, false, true},
		"two packets":  {reply(t, raw, 0x8180, append(append([]byte{}, framed...), framed...)), zone, 2, false, true},
		"invented":     {reply(t, raw, 0x8180, []byte("fake")), zone, 0, false, false},
		"broken off":   {reply(t, raw, 0x8180, framed[:30]), zone, 0, false, false},
		"no such name": {reply(t, raw, 0x8183, nil), zone, 0, false, false},
		"cut":          {reply(t, raw, 0x8380, nil), zone, 0, true, false},
		"other domain": {reply(t, raw, 0x8180, framed), other, 0, false, false},
		"a question":   {raw, zone, 0, false, false},
		"rubbish":      {[]byte{1, 2, 3}, zone, 0, false, false},
	} {
		n, packets, cut, ok := answer(c.raw, c.zone)
		if len(packets) != c.packets || cut != c.cut || ok != c.ok || ok && n != number {
			t.Error(name, n, len(packets), cut, ok)
		}
	}
}

func server(t *testing.T, address string) *resolver {
	a, _ := toAddress(address)
	c, err := net.Dial("udp", "127.0.0.1:9")
	if err != nil {
		t.Fatal(err)
	}
	return &resolver{addr: a, conn: c}
}

func toAddress(s string) (M.Socksaddr, bool) { return address(s) }

func TestServers(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	good, bad := server(t, "192.0.2.1"), server(t, "192.0.2.2:5353")
	l := newLine(ctx, zone, []*resolver{good, bad})
	defer l.Close()
	l.mu.Lock()
	bad.score = .3
	count := map[*resolver]int{}
	for range 4000 {
		count[l.pick()]++
	}
	// silent for too long: hardly any questions, however good it was
	good.heard, good.asked = time.Now().Add(-time.Minute), map[uint16]time.Time{1: time.Now().Add(-3 * time.Second)}
	silent := map[*resolver]int{}
	for range 4000 {
		silent[l.pick()]++
	}
	l.mu.Unlock()
	if count[bad] == 0 || count[good] < 20*count[bad] {
		t.Error("a bad server gets too much or nothing:", count[good], count[bad])
	}
	if silent[good] > 3000 {
		t.Error("a dead server still gets", silent[good])
	}
	if known := l.known(); known[good.addr] || !known[bad.addr] {
		t.Error("known: ", known)
	}
	// it answers again on a new socket, and there never are too many
	more := []*resolver{server(t, "192.0.2.1")}
	for _, a := range []string{"192.0.2.3", "192.0.2.4", "192.0.2.5", "192.0.2.6", "192.0.2.7", "192.0.2.8"} {
		more = append(more, server(t, a))
	}
	l.add(more)
	l.mu.Lock()
	defer l.mu.Unlock()
	seen := map[M.Socksaddr]bool{}
	for _, r := range l.servers {
		if seen[r.addr] || r == bad || r == good {
			t.Error("still there: ", r.addr)
		}
		seen[r.addr] = true
	}
	if len(l.servers) != serverMax || !good.gone || !bad.gone {
		t.Error(len(l.servers), good.gone, bad.gone)
	}
}
