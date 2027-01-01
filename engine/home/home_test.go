package home

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	mr "math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/log"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
)

func init() {
	outside = nil // no questions to the internet
	insideOnly = true
	allowed = func(door string) bool { return strings.HasPrefix(door, "127.0.0.1:") }
}

// panel is the meeting point.
type panel struct {
	*httptest.Server
	door  string
	asked atomic.Int64

	mu      sync.Mutex
	waiting map[string]chan any             // bridge: phones for it
	answers map[string]chan json.RawMessage // phone: what the bridge said
	says    int                             // instead of an answer to phones
	knocks  int
	lie     bool            // phones do not know their outside port
	closed  bool            // no packet comes through the router
	dead    map[string]bool // bridges that answer, but cannot be reached
}

func (p *panel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	switch r.URL.Path {
	case "/bridge":
		if key == "wrong" {
			w.WriteHeader(404)
			return
		}
		p.mu.Lock()
		c := p.waiting[key]
		if c == nil {
			c = make(chan any, 9)
			p.waiting[key] = c
		}
		p.mu.Unlock()
		phones := []any{}
		select {
		case x := <-c:
			phones = append(phones, x)
		case <-time.After(time.Second):
		case <-r.Context().Done():
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"name": key, "doors": []string{p.door, "192.168.1.1:80"}, "phones": phones})
	case "/bridge/knock":
		var k struct{ At, Word string }
		json.NewDecoder(r.Body).Decode(&k)
		p.mu.Lock()
		p.knocks++
		closed := p.closed
		p.mu.Unlock()
		if c, err := net.Dial("udp", k.At); err == nil && !closed {
			c.Write([]byte(knockWord + "somebody else"))
			c.Write([]byte(knockWord + k.Word))
			c.Close()
		}
		w.Write([]byte("{}"))
	case "/bridge/answer":
		var a struct {
			ID   string
			Side json.RawMessage
		}
		json.NewDecoder(r.Body).Decode(&a)
		p.mu.Lock()
		if p.dead[key] {
			a.Side = json.RawMessage(`{"user":"abcd","pass":"abcdefghijklmnopqrstuvwxyz","print":"00","ways":["127.0.0.1:9"]}`)
		}
		p.answers[a.ID] <- a.Side
		p.mu.Unlock()
		w.Write([]byte("{}"))
	case "/meet":
		p.asked.Add(1)
		if p.says != 0 {
			w.WriteHeader(p.says)
			return
		}
		var q struct {
			Side
			Not string
		}
		json.NewDecoder(r.Body).Decode(&q)
		p.mu.Lock()
		var bridge string
		for b := range p.waiting {
			if b != q.Not && (bridge == "" || b < bridge) {
				bridge = b
			}
		}
		if bridge == "" {
			p.mu.Unlock()
			w.WriteHeader(204)
			return
		}
		id := q.User
		if p.lie {
			q.Ways = []string{"127.0.0.1:9"}
		}
		answer := make(chan json.RawMessage, 1)
		p.answers[id] = answer
		p.waiting[bridge] <- map[string]any{"id": id, "user": q.User, "pass": q.Pass, "print": q.Print, "ways": q.Ways}
		p.mu.Unlock()
		select {
		case a := <-answer:
			var m map[string]any
			json.Unmarshal(a, &m)
			m["bridge"] = bridge
			json.NewEncoder(w).Encode(m)
		case <-time.After(5 * time.Second):
			w.WriteHeader(504)
		}
	}
}

// echo is a door that sends everything back, until it hears "bye".
func echo(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { io.Copy(c, c); c.Close() }()
		}
	}()
	return l.Addr().String()
}

func meeting(t *testing.T) *panel {
	p := &panel{door: echo(t), waiting: map[string]chan any{}, answers: map[string]chan json.RawMessage{}, dead: map[string]bool{}}
	p.Server = httptest.NewServer(p)
	t.Cleanup(p.Close)
	return p
}

func (p *panel) bridge(t *testing.T, key string) *Bridge { return p.bridgeWith(t, key, 0, false) }

func (p *panel) bridgeWith(t *testing.T, key string, port int, open bool) *Bridge {
	in, err := NewBridge(context.Background(), nil, log.NewNOPFactory().Logger(), "home", BridgeOptions{URI: p.URL + "/bridge", Key: key, Version: "1", Port: port, Limits: Limits{Open: open}})
	if err != nil {
		t.Fatal(err)
	}
	b := in.(*Bridge)
	here127(b)
	b.Start(adapter.StartStateStarted, nil)
	t.Cleanup(func() { b.Close() })
	for range 100 {
		p.mu.Lock()
		there := p.waiting[key] != nil
		p.mu.Unlock()
		if there || key == "wrong" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	return b
}

func (p *panel) phone(t *testing.T) *Outbound {
	o, err := NewOutbound(context.Background(), nil, log.NewNOPFactory().Logger(), "home", Options{URI: p.URL + "/meet", Servers: []string{p.Listener.Addr().String()}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(o.(*Outbound).reset)
	return o.(*Outbound)
}

func (o *Outbound) to(t *testing.T, door string) net.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	c, err := o.DialContext(ctx, N.NetworkTCP, M.ParseSocksaddr(door))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// there sends size bytes, says that this was all, and wants them back.
func there(c net.Conn, size int) error {
	data := make([]byte, size)
	rand.Read(data)
	go func() { c.Write(data); c.(N.WriteCloser).CloseWrite() }()
	c.SetReadDeadline(time.Now().Add(20 * time.Second))
	back, err := io.ReadAll(c)
	if err == nil && !bytes.Equal(back, data) {
		err = errors.New("something else came back")
	}
	return err
}

func TestManyConnectionsInOneLine(t *testing.T) {
	p := meeting(t)
	b, o := p.bridge(t, "a"), p.phone(t)
	var wait sync.WaitGroup
	for range 40 {
		wait.Go(func() {
			if err := there(o.to(t, p.door), 300_000); err != nil {
				t.Error(err)
			}
		})
	}
	wait.Wait()
	if s := b.Status(); s.Phones != 1 || s.Up != 40*300_000 || s.Down != s.Up || p.asked.Load() != 1 || s.State != "waiting" || s.Name != "a" {
		t.Fatal(s, p.asked.Load())
	}
}

func TestOnlyOurDoors(t *testing.T) {
	p := meeting(t)
	b, o := p.bridge(t, "a"), p.phone(t)
	there(o.to(t, p.door), 10)
	for _, door := range []string{echo(t), "192.168.1.1:80", "8.8.8.8:53"} {
		c := o.to(t, door)
		c.SetReadDeadline(time.Now().Add(3 * time.Second))
		if n, err := c.Read(make([]byte, 1)); err == nil || n > 0 || errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(door, n, err)
		}
	}
	if s := b.Status(); len(s.Doors) != 1 {
		t.Fatal("a door into the home: ", s.Doors)
	}
	for door, want := range map[string]bool{"8.8.8.8:8388": true, "10.0.0.1:80": false, "192.168.0.1:80": false, "169.254.1.1:80": false, "100.100.1.1:1": false, "224.0.0.1:1": false, "0.0.0.0:1": false, "[2001:db8::1]:1": false, "x": false} {
		if public(door) != want {
			t.Error(door)
		}
	}
}

func TestBridgeGoesAway(t *testing.T) {
	p := meeting(t)
	first, _ := p.bridge(t, "a"), p.bridge(t, "b")
	o := p.phone(t)
	c := o.to(t, p.door)
	c.Write([]byte("x"))
	io.ReadFull(c, make([]byte, 1))
	p.mu.Lock()
	delete(p.waiting, "a")
	p.mu.Unlock()
	first.Close()
	start := time.Now()
	if _, err := c.Read(make([]byte, 1)); err == nil || time.Since(start) > 2*time.Second {
		t.Fatal("still open", err, time.Since(start))
	}
	if err := there(o.to(t, p.door), 100_000); err != nil {
		t.Fatal(err)
	}
}

func TestBridgeThatCannotBeReached(t *testing.T) {
	p := meeting(t)
	p.bridge(t, "a")
	p.bridge(t, "b")
	p.dead["a"] = true
	o := p.phone(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	start := time.Now()
	c, err := o.DialContext(ctx, N.NetworkTCP, M.ParseSocksaddr(p.door))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err = there(c, 1000); err != nil {
		t.Fatal(err)
	}
	t.Log("the other one after", time.Since(start).Round(100*time.Millisecond))
}

func TestNobodyThere(t *testing.T) {
	p := meeting(t)
	o := p.phone(t)
	for range 5 {
		if _, err := o.DialContext(context.Background(), N.NetworkTCP, M.ParseSocksaddr(p.door)); !errors.Is(err, errNobody) {
			t.Fatal(err)
		}
	}
	if p.asked.Load() != 1 {
		t.Fatal("asked too often: ", p.asked.Load())
	}
	o.InterfaceUpdated(context.Background()) // another network, another try
	p.bridge(t, "a")
	if err := there(o.to(t, p.door), 1000); err != nil {
		t.Fatal(err)
	}
}

func TestPanelSaysNo(t *testing.T) {
	for says, most := range map[int]int64{403: 1, 429: 1, 504: 4} { // 504: another bridge may answer
		p := meeting(t)
		p.says = says
		o := p.phone(t)
		o.servers = append(o.servers, o.servers[0], o.servers[0])
		for range 2 {
			if _, err := o.DialContext(context.Background(), N.NetworkTCP, M.ParseSocksaddr(p.door)); err == nil {
				t.Fatal("connected")
			}
		}
		if p.asked.Load() != most {
			t.Error(says, " asked ", p.asked.Load())
		}
	}
}

func TestLimits(t *testing.T) {
	p := meeting(t)
	b, o := p.bridge(t, "a"), p.phone(t)
	there(o.to(t, p.door), 10)
	b.SetLimits(Limits{Speed: 1 << 20})
	start := time.Now()
	if err := there(o.to(t, p.door), 3<<20); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d < 2*time.Second || d > 6*time.Second {
		t.Fatal("3 MB at 1 MB/s took ", d)
	}
	c := o.to(t, p.door)
	b.SetLimits(Limits{Full: true})
	if _, err := c.Read(make([]byte, 1)); err == nil {
		t.Fatal("still open")
	}
	time.Sleep(100 * time.Millisecond)
	if s := b.Status(); s.Phones != 0 {
		t.Fatal(s)
	}
}

func TestRefused(t *testing.T) {
	b := meeting(t).bridge(t, "wrong")
	for range 50 {
		if b.Status().State == "refused" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal(b.Status())
}

// lossy forgets packets in both directions.
type lossy struct {
	N.Dialer
	part float64
}

type forgetful struct {
	net.PacketConn
	part float64
}

func (l lossy) ListenPacket(ctx context.Context, to M.Socksaddr) (net.PacketConn, error) {
	c, err := l.Dialer.ListenPacket(ctx, to)
	return forgetful{c, l.part}, err
}

func (f forgetful) ReadFrom(b []byte) (int, net.Addr, error) {
	for {
		n, a, err := f.PacketConn.ReadFrom(b)
		if err != nil || mr.Float64() >= f.part {
			return n, a, err
		}
	}
}

func (f forgetful) WriteTo(b []byte, a net.Addr) (int, error) {
	if mr.Float64() < f.part {
		return len(b), nil
	}
	return f.PacketConn.WriteTo(b, a)
}

func TestLostPackets(t *testing.T) {
	p := meeting(t)
	p.bridge(t, "a")
	for range 4 {
		o := p.phone(t)
		o.dialer = lossy{o.dialer, .12}
		start := time.Now()
		c := o.to(t, p.door)
		up := time.Since(start)
		if err := there(c, 4<<20); err != nil {
			t.Fatal(err)
		}
		t.Log("connected after", up.Round(10*time.Millisecond), "4 MB there and back after", time.Since(start).Round(10*time.Millisecond))
	}
}
