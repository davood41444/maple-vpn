// Package home is a way to our own servers through a computer at somebody's home outside of Iran, the bridge. Phone and
// bridge meet through the panel, tell each other their addresses, and then talk directly, as two people in a video call
// do: no port has to be open at the bridge, and its address is that of a home and not of a server.
//
// The idea is that of Snowflake and of Psiphon's Conduit; the code is our own, with the libraries of Pion. On the way it
// is a call (ICE, then DTLS). Inside of it runs QUIC with BBR instead of the SCTP of a real call, because that gives up
// nearly all of its speed when a few packets get lost.
//
// The outbound is only the cable: another outbound names it as its "detour" and speaks its protocol inside. A bridge can
// therefore neither read anything nor be used for anything but the doors of our servers.
package home

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	E "github.com/sagernet/sing/common/exceptions"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"

	"github.com/pion/dtls/v3"
	"github.com/pion/dtls/v3/pkg/crypto/selfsign"
	dnet "github.com/pion/dtls/v3/pkg/net"
	"github.com/pion/ice/v4"
	"github.com/pion/logging"
	"github.com/pion/transport/v5"
	"github.com/sagernet/quic-go"
	bbr "github.com/sagernet/sing-quic/congestion_meta2"
)

const Type = "home"

const (
	packetSize = 1200
	askWait    = 2500 * time.Millisecond // for somebody who tells us our own address
	wayWait    = 6 * time.Second         // for a way between us
	meetWait   = 12 * time.Second        // for the whole line
)

// Side is what one end tells the other through the panel.
type Side struct {
	User  string   `json:"user"`
	Pass  string   `json:"pass"`
	Print string   `json:"print"` // of the certificate
	Ways  []string `json:"ways"`  // address:port
}

// outside are servers that answer with the address from which a question came (STUN). All are asked, the first one counts.
var outside = []string{"stun.cloudflare.com:3478", "stun.l.google.com:19302", "stun.nextcloud.com:3478"}

// socket is one UDP port with everything that runs over it.
type socket struct {
	conn net.PacketConn
	mux  *ice.UniversalUDPMuxDefault
	here netip.AddrPort                    // in the own network
	side atomic.Pointer[func([]byte) bool] // packets that do not belong to a call; true: it was one
}

func (s *socket) listen(f func([]byte) bool) { s.side.Store(&f) }

// plain hides what the library would ask the phone about its networks: Android does not tell.
type plain struct {
	net.PacketConn
	here   net.Addr
	socket *socket
}

func (p plain) LocalAddr() net.Addr { return p.here }

func (p plain) ReadFrom(b []byte) (int, net.Addr, error) {
	for {
		n, a, err := p.PacketConn.ReadFrom(b)
		if f := p.socket.side.Load(); f != nil && err == nil && (*f)(b[:n]) {
			continue
		}
		if s, ok := a.(M.Socksaddr); ok {
			a = s.UDPAddr()
		}
		return n, a, err
	}
}

type noNet struct{ transport.Net }

func (noNet) Interfaces() ([]*transport.Interface, error) { return nil, nil }

func quiet() logging.LoggerFactory {
	return &logging.DefaultLoggerFactory{Writer: io.Discard, DefaultLogLevel: logging.LogLevelDisabled}
}

// open makes a socket, or takes conn if there is one already.
func open(ctx context.Context, dialer N.Dialer, conn net.PacketConn) (_ *socket, err error) {
	far := M.ParseSocksaddr("1.1.1.1:3478") // nothing is sent there
	if conn == nil {
		if conn, err = dialer.ListenPacket(ctx, far); err != nil {
			return nil, err
		}
	}
	if c, ok := conn.(interface{ SetReadBuffer(int) error }); ok {
		c.SetReadBuffer(4 << 20)
	}
	if c, ok := conn.(interface{ SetWriteBuffer(int) error }); ok {
		c.SetWriteBuffer(4 << 20)
	}
	s := &socket{conn: conn, here: M.SocksaddrFromNet(conn.LocalAddr()).AddrPort()}
	if !s.here.Addr().IsValid() || s.here.Addr().IsUnspecified() {
		probe, err := dialer.DialContext(ctx, N.NetworkUDP, far)
		if err != nil {
			conn.Close()
			return nil, err
		}
		s.here = netip.AddrPortFrom(M.SocksaddrFromNet(probe.LocalAddr()).Addr.Unmap(), s.here.Port())
		probe.Close()
	}
	s.mux = ice.NewUniversalUDPMuxDefault(ice.UniversalUDPMuxParams{UDPConn: plain{conn, net.UDPAddrFromAddrPort(s.here), s}, Net: noNet{}, Logger: quiet().NewLogger("ice")})
	return s, nil
}

func (s *socket) close() {
	s.mux.Close()
	s.conn.Close()
}

// ways are the addresses under which the other end may reach this socket.
func (s *socket) ways(ctx context.Context, resolve func(context.Context, string) (netip.Addr, error)) []string {
	ctx, cancel := context.WithTimeout(ctx, askWait)
	found := make(chan string, len(outside))
	var wait sync.WaitGroup
	var enough atomic.Bool
	for _, name := range outside {
		wait.Go(func() {
			host, port, _ := net.SplitHostPort(name)
			a, err := resolve(ctx, host)
			if err != nil {
				return
			}
			to := M.ParseSocksaddrHostPortStr(a.String(), port)
			for ctx.Err() == nil && !enough.Load() { // a question or its answer may get lost
				if x, err := s.mux.GetXORMappedAddr(to.UDPAddr(), 700*time.Millisecond); err == nil {
					found <- x.String()
					return
				}
			}
		})
	}
	go func() { wait.Wait(); close(found); cancel() }()
	all := []string{s.here.String()}
	if seen, ok := <-found; ok && seen != all[0] {
		all = append(all, seen)
	}
	enough.Store(true)
	return all
}

// party is one end of one line before it exists.
type party struct {
	agent *ice.Agent
	cert  tls.Certificate
	Side
}

func (s *socket) party(ways []string) (*party, error) {
	cert, err := selfsign.GenerateSelfSigned()
	if err != nil {
		return nil, err
	}
	a, err := ice.NewAgentWithOptions(ice.WithUDPMux(s.mux.UDPMuxDefault), ice.WithCandidateTypes([]ice.CandidateType{ice.CandidateTypeHost}),
		ice.WithNetworkTypes([]ice.NetworkType{ice.NetworkTypeUDP4}), ice.WithMulticastDNSMode(ice.MulticastDNSModeDisabled), ice.WithNet(noNet{}),
		ice.WithIncludeLoopback(), ice.WithLoggerFactory(quiet()), ice.WithKeepaliveInterval(5*time.Second), ice.WithDisconnectedTimeout(12*time.Second),
		ice.WithFailedTimeout(8*time.Second), ice.WithMaxBindingRequests(40), ice.WithHostAcceptanceMinWait(0), ice.WithSrflxAcceptanceMinWait(150*time.Millisecond), ice.WithPrflxAcceptanceMinWait(300*time.Millisecond))
	if err != nil {
		return nil, err
	}
	p := &party{agent: a, cert: cert, Side: Side{Print: fingerprint(cert.Certificate[0]), Ways: ways}}
	done := make(chan struct{})
	var once sync.Once
	a.OnCandidate(func(c ice.Candidate) {
		if c == nil {
			once.Do(func() { close(done) })
		}
	})
	if err = a.GatherCandidates(); err == nil {
		select {
		case <-done:
			p.User, p.Pass, err = a.GetLocalUserCredentials()
		case <-time.After(2 * time.Second):
			err = errors.New("home: no socket")
		}
	}
	if err != nil {
		a.Close()
		return nil, err
	}
	return p, nil
}

func fingerprint(certificate []byte) string {
	s := sha256.Sum256(certificate)
	return hex.EncodeToString(s[:])
}

// call makes the line. asked: this end was asked, by a phone.
func (p *party) call(ctx context.Context, they Side, asked bool) (conn *quic.Conn, err error) {
	ctx, cancel := context.WithTimeout(ctx, meetWait)
	defer cancel()
	var parts []io.Closer
	defer func() {
		if err != nil {
			for i := len(parts) - 1; i >= 0; i-- {
				parts[i].Close()
			}
			p.agent.Close()
		}
	}()
	if len(they.Ways) > 8 {
		they.Ways = they.Ways[:8]
	}
	for i, w := range they.Ways {
		a, err := netip.ParseAddrPort(w)
		if err != nil || !a.Addr().Is4() {
			continue
		}
		var c ice.Candidate
		if i == 0 {
			c, err = ice.NewCandidateHost(&ice.CandidateHostConfig{Network: "udp", Address: a.Addr().String(), Port: int(a.Port()), Component: 1})
		} else {
			c, err = ice.NewCandidateServerReflexive(&ice.CandidateServerReflexiveConfig{Network: "udp", Address: a.Addr().String(), Port: int(a.Port()), Component: 1, RelAddr: "0.0.0.0", RelPort: 9})
		}
		if err == nil {
			p.agent.AddRemoteCandidate(c)
		}
	}
	meet, secure := p.agent.Dial, dtls.Server
	if asked {
		meet, secure = p.agent.Accept, dtls.Client
	}
	search, stop := context.WithTimeout(ctx, wayWait)
	way, err := meet(search, they.User, they.Pass)
	stop()
	if err != nil {
		return nil, E.Cause(err, "home: no way between us")
	}
	d, err := secure(dnet.PacketConnFromConn(way), way.RemoteAddr(), &dtls.Config{Certificates: []tls.Certificate{p.cert}, InsecureSkipVerify: true, ClientAuth: dtls.RequireAnyClientCert,
		ExtendedMasterSecret: dtls.RequireExtendedMasterSecret, LoggerFactory: quiet(), FlightInterval: 400 * time.Millisecond,
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			if len(raw) == 0 || fingerprint(raw[0]) != they.Print {
				return errors.New("somebody else")
			}
			return nil
		}})
	if err != nil {
		return nil, err
	}
	parts = append(parts, d)
	if err = d.HandshakeContext(ctx); err != nil {
		return nil, E.Cause(err, "home: no secure way")
	}
	inner := &tls.Config{NextProtos: []string{"maple-home"}, MinVersion: tls.VersionTLS13} // DTLS has made sure already who it is
	settings := &quic.Config{MaxIdleTimeout: 15 * time.Second, KeepAlivePeriod: 5 * time.Second, HandshakeIdleTimeout: meetWait, InitialPacketSize: packetSize, DisablePathMTUDiscovery: true,
		MaxIncomingStreams: 1 << 20, InitialStreamReceiveWindow: 1 << 20, MaxStreamReceiveWindow: 8 << 20, InitialConnectionReceiveWindow: 2 << 20, MaxConnectionReceiveWindow: 24 << 20}
	if asked {
		inner.Certificates = []tls.Certificate{p.cert}
		l, err := quic.Listen(records{d}, inner, settings)
		if err != nil {
			return nil, err
		}
		parts = append(parts, l)
		if conn, err = l.Accept(ctx); err != nil {
			return nil, err
		}
	} else {
		inner.InsecureSkipVerify = true
		if conn, err = quic.Dial(ctx, records{d}, way.RemoteAddr(), inner, settings); err != nil {
			return nil, err
		}
	}
	conn.SetCongestionControl(bbr.NewBbrSenderWithProfile(conn.InitialPacketSize(), bbr.ProfileStandard))
	context.AfterFunc(conn.Context(), func() {
		for i := len(parts) - 1; i >= 0; i-- {
			parts[i].Close()
		}
		p.agent.Close()
	})
	return conn, nil
}

// records lets QUIC put its packets into the records of a DTLS connection.
type records struct{ net.Conn }

func (r records) ReadFrom(b []byte) (int, net.Addr, error) {
	n, err := r.Read(b)
	return n, r.RemoteAddr(), err
}

func (r records) WriteTo(b []byte, _ net.Addr) (int, error) { return r.Write(b) }

// A connection begins with the door to which it wants: its length in two bytes, and "address:port".

func writeDoor(w io.Writer, door string) error {
	_, err := w.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(door))), door...))
	return err
}

func readDoor(r io.Reader) (string, error) {
	var size [2]byte
	if _, err := io.ReadFull(r, size[:]); err != nil {
		return "", err
	}
	n := binary.BigEndian.Uint16(size[:])
	if n > 64 {
		return "", errors.New("home: bad door")
	}
	door := make([]byte, n)
	_, err := io.ReadFull(r, door)
	return string(door), err
}
