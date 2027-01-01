package home

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
)

// fakeRouter is a router with UPnP.
type fakeRouter struct {
	*httptest.Server
	mu      sync.Mutex
	ports   map[string]string // port: for how long
	code    int               // refuses with that
	lasting bool
	opened  int
}

func (f *fakeRouter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		io.WriteString(w, `<root><device><serviceList><service><serviceType>urn:schemas-upnp-org:service:Layer3Forwarding:1</serviceType><controlURL>/no</controlURL></service>
			<service><serviceType>urn:schemas-upnp-org:service:WANIPConnection:2</serviceType><serviceId>x</serviceId><controlURL>/ctl/IPConn</controlURL></service></serviceList></device></root>`)
		return
	}
	body, _ := io.ReadAll(r.Body)
	get := func(k string) string {
		if m := regexp.MustCompile("<" + k + ">([^<]*)</").FindSubmatch(body); m != nil {
			return string(m[1])
		}
		return "?"
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	fail := func(n int) { w.WriteHeader(500); fmt.Fprintf(w, "<errorCode>%d</errorCode>", n) }
	if r.URL.Path != "/ctl/IPConn" || get("NewProtocol") != "UDP" {
		fail(401)
		return
	}
	port, _ := strings.CutPrefix(r.Header.Get("SOAPAction"), `"urn:schemas-upnp-org:service:WANIPConnection:2#`)
	switch {
	case f.code != 0:
		fail(f.code)
	case port == `AddPortMapping"`:
		if f.lasting && get("NewLeaseDuration") != "0" {
			fail(725)
			return
		}
		if get("NewInternalClient") != "127.0.0.1" || get("NewInternalPort") != get("NewExternalPort") {
			fail(402)
			return
		}
		f.ports[get("NewExternalPort")] = get("NewLeaseDuration")
		f.opened++
	case port == `DeletePortMapping"`:
		delete(f.ports, get("NewExternalPort"))
	default:
		fail(401)
	}
}

// home starts a router; place is what it says about itself, "" = the truth.
func home(t *testing.T, place string) *fakeRouter {
	f := &fakeRouter{ports: map[string]string{}}
	f.Server = httptest.NewServer(f)
	s, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if place == "" {
		place = f.URL + "/root.xml"
	}
	go func() {
		b := make([]byte, 2000)
		for {
			n, a, err := s.ReadFrom(b)
			if err != nil {
				return
			}
			if strings.HasPrefix(string(b[:n]), "M-SEARCH") {
				s.WriteTo([]byte("HTTP/1.1 200 OK\r\nST: x\r\nLocation: "+place+"\r\n\r\n"), a)
			}
		}
	}()
	old := searchAt
	searchAt = s.LocalAddr().String()
	t.Cleanup(func() { s.Close(); f.Close(); searchAt = old })
	return f
}

func freePort(t *testing.T) int {
	c, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).Port
}

// until waits for a state of the bridge.
func until(t *testing.T, b *Bridge, ok func(Status) bool) Status {
	t.Helper()
	for range 200 {
		if s := b.Status(); ok(s) {
			return s
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("never: %+v", b.Status())
	return Status{}
}

func (f *fakeRouter) has(port int) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ports[fmt.Sprint(port)]
}

func here127(b *Bridge) { // in tests there is no network card to ask
	b.dialer = loopback{b.dialer}
}

type loopback struct{ N.Dialer }

func (l loopback) DialContext(ctx context.Context, network string, to M.Socksaddr) (net.Conn, error) {
	if network == N.NetworkUDP {
		to = M.ParseSocksaddr("127.0.0.1:9")
	}
	return l.Dialer.DialContext(ctx, network, to)
}

func TestPortInTheRouter(t *testing.T) {
	f, p, port := home(t, ""), meeting(t), freePort(t)
	b := p.bridgeWith(t, "a", port, true)
	s := until(t, b, func(s Status) bool { return s.Looked })
	if !s.Reached || s.Router != "open" || s.Port != port || f.has(port) != "3600" {
		t.Fatalf("%+v %v", s, f.ports)
	}
	if err := there(p.phone(t).to(t, p.door), 100_000); err != nil {
		t.Fatal(err)
	}
	b.SetLimits(Limits{}) // not any more
	until(t, b, func(s Status) bool { return s.Looked && s.Router == "" && f.has(port) == "" })
	b.SetLimits(Limits{Open: true})
	until(t, b, func(s Status) bool { return s.Router == "open" && f.has(port) != "" })
	b.Close()
	if f.has(port) != "" {
		t.Fatal("the port is still open")
	}
}

func TestPortRefused(t *testing.T) {
	f, p := home(t, ""), meeting(t)
	p.closed, f.code = true, 606
	s := until(t, p.bridgeWith(t, "a", freePort(t), true), func(s Status) bool { return s.Looked })
	if s.Reached || s.Router != "refused" {
		t.Fatalf("%+v", s)
	}
}

func TestRouterThatOnlyKnowsForever(t *testing.T) {
	f, p, port := home(t, ""), meeting(t), freePort(t)
	f.lasting = true
	b := p.bridgeWith(t, "a", port, true)
	if s := until(t, b, func(s Status) bool { return s.Looked }); s.Router != "open" || f.has(port) != "0" {
		t.Fatalf("%+v %v", s, f.ports)
	}
	b.Close()
	if f.has(port) != "" {
		t.Fatal("open for ever")
	}
}

func TestRouterThatSendsUsElsewhere(t *testing.T) { // a device in the network must not send the bridge to other addresses
	home(t, "http://192.0.2.7:80/root.xml")
	p := meeting(t)
	p.closed = true
	if s := until(t, p.bridgeWith(t, "a", freePort(t), true), func(s Status) bool { return s.Looked }); s.Router != "none" {
		t.Fatalf("%+v", s)
	}
}

// Without permission the router is not asked, and a port that somebody opened by hand is noticed.
func TestPortByHand(t *testing.T) {
	f, p, port := home(t, ""), meeting(t), freePort(t)
	s := until(t, p.bridgeWith(t, "a", port, false), func(s Status) bool { return s.Looked })
	if !s.Reached || s.Router != "" || f.opened != 0 {
		t.Fatalf("%+v %d", s, f.opened)
	}
}

func TestPortIsTaken(t *testing.T) {
	c, err := net.ListenPacket("udp4", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	p := meeting(t)
	p.bridgeWith(t, "a", c.LocalAddr().(*net.UDPAddr).Port, false)
	if err := there(p.phone(t).to(t, p.door), 10_000); err != nil { // it works with another one
		t.Fatal(err)
	}
}

// The network of such a phone has another outside port for the bridge than the one it knows.
func TestStrictPhone(t *testing.T) {
	p, port := meeting(t), freePort(t)
	b := p.bridgeWith(t, "a", port, false)
	until(t, b, func(s Status) bool { return s.Reached })
	p.mu.Lock()
	p.lie = true
	p.mu.Unlock()
	if err := there(p.phone(t).to(t, p.door), 100_000); err != nil {
		t.Fatal(err)
	}
}
