package warp

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	stdtls "crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/transport/wireguard"
	"github.com/sagernet/sing-tun"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"

	"golang.org/x/net/http2"
)

var inside = M.ParseSocksaddr("10.9.9.9:80")

func newKey(t *testing.T) (*ecdsa.PrivateKey, string, string) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalECPrivateKey(k)
	public, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	sum := sha256.Sum256(public)
	return k, base64.StdEncoding.EncodeToString(der), base64.StdEncoding.EncodeToString(sum[:])
}

func certificate(t *testing.T, private string) stdtls.Certificate {
	c, k, err := identity(private)
	if err != nil {
		t.Fatal(err)
	}
	pair, err := stdtls.X509KeyPair([]byte(c), []byte(k))
	if err != nil {
		t.Fatal(err)
	}
	return pair
}

// cloud is a small WARP with one machine inside of it, which sends back whatever it gets.
type cloud struct {
	tun.Handler
	t       *testing.T
	l       net.Listener
	client  []byte // the public key that may come in
	opened  atomic.Int64
	wrong   atomic.Int64 // so many machines do not know WARP
	hated   atomic.Value // a name that somebody on the way resets
	deaf    atomic.Bool  // packets vanish, and so does everything else
	mu      sync.Mutex
	current []net.Conn
	names   []string
}

func (c *cloud) JudgeFlow(uint8, netip.AddrPort, netip.AddrPort, []byte) (v tun.FlowVerdict) { return }

func (c *cloud) NewConnectionEx(ctx context.Context, conn net.Conn, _, _ M.Socksaddr, done N.CloseHandlerFunc) {
	go func() {
		io.Copy(conn, conn)
		conn.Close()
	}()
}

// quiet stops to pass anything on when the cloud is deaf.
type quiet struct {
	net.Conn
	c *cloud
}

func (q quiet) Read(b []byte) (int, error) {
	n, err := q.Conn.Read(b)
	for q.c.deaf.Load() && err == nil {
		n, err = q.Conn.Read(b)
	}
	return n, err
}

func (q quiet) Write(b []byte) (int, error) {
	if q.c.deaf.Load() {
		return len(b), nil
	}
	return q.Conn.Write(b)
}

func start(t *testing.T) (*cloud, *Outbound) {
	_, right, pin := newKey(t)
	_, other, _ := newKey(t)
	k, private, _ := newKey(t)
	public, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	c := &cloud{t: t, l: l, client: public}
	c.hated.Store("")
	good, bad := certificate(t, right), certificate(t, other)
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			c.opened.Add(1)
			go c.serve(quiet{conn, c}, good, bad)
		}
	}()
	o, err := New(context.Background(), nil, log.NewNOPFactory().Logger(), "warp", Options{Servers: []string{l.Addr().String(), l.Addr().String()},
		Names: []string{"one.test", "two.test"}, PrivateKey: private, Peer: pin, Address: []string{"172.16.0.2", "fd00::2"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close(); o.(*Outbound).reset(); c.cut() })
	return c, o.(*Outbound)
}

func (c *cloud) cut() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, conn := range c.current {
		conn.Close()
	}
	c.current = nil
}

func (c *cloud) serve(conn net.Conn, good, bad stdtls.Certificate) {
	use := good
	if c.wrong.Add(-1) >= 0 {
		use = bad
	}
	s := stdtls.Server(conn, &stdtls.Config{NextProtos: []string{"h2"}, ClientAuth: stdtls.RequireAnyClientCert,
		GetCertificate: func(h *stdtls.ClientHelloInfo) (*stdtls.Certificate, error) {
			c.mu.Lock()
			c.names = append(c.names, h.ServerName)
			c.mu.Unlock()
			if h.ServerName == c.hated.Load() {
				conn.Close()
			}
			return &use, nil
		}})
	if s.Handshake() != nil {
		conn.Close()
		return
	}
	if k, _ := x509.MarshalPKIXPublicKey(s.ConnectionState().PeerCertificates[0].PublicKey); string(k) != string(c.client) {
		c.t.Error("strange client")
	}
	c.mu.Lock()
	c.current = append(c.current, conn)
	c.mu.Unlock()
	(&http2.Server{}).ServeConn(s, &http2.ServeConnOpts{Handler: http.HandlerFunc(c.tunnel)})
}

func (c *cloud) tunnel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodConnect || r.Header.Get("cf-connect-proto") != "cf-connect-ip" {
		c.t.Error("strange request ", r.Method, r.Header)
	}
	d, err := wireguard.NewDevice(wireguard.DeviceOptions{Context: r.Context(), Logger: log.NewNOPFactory().Logger(), Handler: c, UDPTimeout: time.Minute, MTU: mtu,
		Address: []netip.Prefix{netip.PrefixFrom(inside.Addr, 32)}})
	if err != nil {
		c.t.Error(err)
		return
	}
	d.Start()
	w.WriteHeader(200)
	w.(http.Flusher).Flush()
	sent := make(chan struct{})
	defer func() { d.Close(); <-sent }() // nothing may be written after this function
	go func() {
		defer close(sent)
		bufs, sizes := [][]byte{make([]byte, 1500)}, []int{0}
		for {
			if _, err := d.Read(bufs, sizes, 0); err != nil {
				return
			}
			p := appendVarint(binary.AppendUvarint(nil, 0), uint64(sizes[0]))
			w.Write(append(p, bufs[0][:sizes[0]]...))
			w.(http.Flusher).Flush()
		}
	}()
	in := bufio.NewReader(r.Body)
	for {
		if _, err := readVarint(in); err != nil {
			return
		}
		n, _ := readVarint(in)
		if n > mtu {
			c.t.Error("a packet of ", n)
			return
		}
		p := make([]byte, n)
		if _, err := io.ReadFull(in, p); err != nil {
			return
		}
		d.Write([][]byte{p}, 0)
	}
}

func dial(t *testing.T, o *Outbound, limit time.Duration) net.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	c, err := o.DialContext(ctx, "tcp", inside)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func echo(t *testing.T, c net.Conn, n int) {
	t.Helper()
	c.SetDeadline(time.Now().Add(15 * time.Second))
	out := make([]byte, n)
	rand.Read(out)
	go c.Write(out)
	in := make([]byte, n)
	if _, err := io.ReadFull(c, in); err != nil {
		t.Fatal(err)
	}
	if string(in) != string(out) {
		t.Fatal("something else came back")
	}
}

func TestManyConnectionsInOneLine(t *testing.T) {
	t.Parallel()
	c, o := start(t)
	var all sync.WaitGroup
	for range 20 {
		all.Go(func() {
			conn := dial(t, o, 5*time.Second)
			defer conn.Close()
			echo(t, conn, 300_000)
		})
	}
	all.Wait()
	if n := c.opened.Load(); n != 1 {
		t.Fatal(n, " lines were opened")
	}
}

func TestOtherMachines(t *testing.T) {
	t.Parallel()
	c, o := start(t)
	c.wrong.Store(3)
	echo(t, dial(t, o, 5*time.Second), 1000)
	if n := c.opened.Load(); n != 4 {
		t.Fatal(n, " attempts")
	}
	for _, n := range c.names {
		if n != "one.test" {
			t.Fatal("the name was not to blame: ", c.names)
		}
	}
}

func TestNameThatIsReset(t *testing.T) {
	t.Parallel()
	c, o := start(t)
	c.hated.Store("one.test")
	echo(t, dial(t, o, 5*time.Second), 1000)
	o.reset()
	echo(t, dial(t, o, 5*time.Second), 1000) // remembers the good one
	if len(c.names) != 3 || c.names[2] != "two.test" {
		t.Fatal(c.names)
	}
}

func TestLineIsCut(t *testing.T) {
	t.Parallel()
	c, o := start(t)
	conn := dial(t, o, 5*time.Second)
	echo(t, conn, 1000)
	c.cut()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := conn.Read(make([]byte, 1)); err == nil {
		t.Fatal("still open")
	} else if e, ok := err.(net.Error); ok && e.Timeout() {
		t.Fatal("nobody noticed")
	}
	echo(t, dial(t, o, 5*time.Second), 1000)
}

// The network swallows everything: the line must end by itself, and a new one must work.
func TestSilence(t *testing.T) {
	t.Parallel()
	c, o := start(t)
	conn := dial(t, o, 5*time.Second)
	echo(t, conn, 1000)
	c.deaf.Store(true)
	begin := time.Now()
	conn.Write([]byte("hello"))
	conn.SetDeadline(begin.Add(25 * time.Second))
	_, err := conn.Read(make([]byte, 1))
	if e, ok := err.(net.Error); ok && e.Timeout() {
		t.Fatal("nobody noticed")
	}
	if took := time.Since(begin); took > deafTime+pingWait+2*time.Second {
		t.Error("noticed after ", took)
	}
	c.deaf.Store(false)
	echo(t, dial(t, o, 5*time.Second), 1000)
}

func TestNobodyThere(t *testing.T) {
	t.Parallel()
	c, o := start(t)
	c.l.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := o.DialContext(ctx, "tcp", inside); err == nil {
		t.Fatal("how?")
	}
}

func TestBadOptions(t *testing.T) {
	_, private, pin := newKey(t)
	for i, bad := range []Options{{}, {Servers: []string{"1.2.3.4"}}, {Servers: []string{"1.2.3.4:443"}, Peer: "x", PrivateKey: private},
		{Servers: []string{"1.2.3.4:443"}, Peer: pin, PrivateKey: "x"}, {Servers: []string{"1.2.3.4:443"}, Peer: pin, PrivateKey: private, Address: []string{"?"}}} {
		if _, err := New(context.Background(), nil, log.NewNOPFactory().Logger(), "warp", bad); err == nil {
			t.Error(i, " was accepted")
		}
	}
}
