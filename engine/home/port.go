package home

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/sagernet/sing-box/adapter"
	M "github.com/sagernet/sing/common/metadata"
	"github.com/sagernet/sing/service"
)

// Some mobile networks give a phone another outside port for everybody it talks to ("symmetric NAT"). The bridge then
// does not know where to answer, and its own router throws the phone's packets away. So the bridge always has the same
// port, and that one may be open: by the router itself, which the bridge asks if the people at this home want that
// (UPnP), or by hand. Whether it is really open only somebody outside can tell: the panel knocks.
const (
	mapTime   = time.Hour        // the router closes the port by itself when the bridge does not ask again
	portEvery = 15 * time.Minute // between two looks
	knockWait = 3 * time.Second
	portName  = "Maple Bridge"
	knockWord = "maple-knock "
)

// the answers of a router
var (
	errNoRouter = errors.New("no router answers")
	errRefuses  = errors.New("the router refuses")
)

// searchAt is where routers listen for questions.
var searchAt = "239.255.255.250:1900"

// router is one that opens ports when it is asked.
type router struct {
	control string // the address for orders
	service string
	here    netip.Addr // this computer, as the router sees it
	client  *http.Client
	lasting bool // it only knows ports that stay open
}

var (
	placeLine  = regexp.MustCompile(`(?im)^location:\s*(\S+)`)
	wanService = regexp.MustCompile(`(?s)<serviceType>\s*(urn:schemas-upnp-org:service:WAN(?:IP|PPP)Connection:\d)\s*</serviceType>.*?<controlURL>\s*([^<]+?)\s*</controlURL>`)
	baseURL    = regexp.MustCompile(`<URLBase>\s*([^<]+?)\s*</URLBase>`)
	errorCode  = regexp.MustCompile(`<errorCode>\s*(\d+)\s*</errorCode>`)
)

// findRouter asks in the home network who the router is. Only the router itself may send us to an address, and only to its own.
func findRouter(ctx context.Context, here netip.Addr, client *http.Client) (*router, error) {
	s, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.AddrPortFrom(here, 0)))
	if err != nil {
		return nil, err
	}
	defer s.Close()
	to, err := net.ResolveUDPAddr("udp4", searchAt)
	if err != nil {
		return nil, err
	}
	tried := map[string]bool{}
	buffer := make([]byte, 4<<10)
	for range 2 {
		for _, kind := range []string{"1", "2"} {
			s.WriteToUDP([]byte("M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 2\r\nST: urn:schemas-upnp-org:device:InternetGatewayDevice:"+kind+"\r\n\r\n"), to)
		}
		s.SetReadDeadline(time.Now().Add(2500 * time.Millisecond))
		for ctx.Err() == nil {
			n, from, err := s.ReadFromUDPAddrPort(buffer)
			if err != nil {
				break
			}
			m := placeLine.FindSubmatch(buffer[:n])
			if m == nil || tried[string(m[1])] {
				continue
			}
			tried[string(m[1])] = true
			if r := readRouter(ctx, string(m[1]), from.Addr().Unmap(), client); r != nil {
				r.here = here
				return r, nil
			}
		}
	}
	return nil, errNoRouter
}

func readRouter(ctx context.Context, place string, from netip.Addr, client *http.Client) *router {
	u, err := url.Parse(place)
	if err != nil || u.Scheme != "http" || u.Hostname() != from.String() || !from.IsPrivate() && !from.IsLoopback() {
		return nil
	}
	page, _, err := fetch(ctx, client, http.MethodGet, place, nil, "")
	if err != nil {
		return nil
	}
	m := wanService.FindSubmatch(page)
	if m == nil {
		return nil
	}
	if b := baseURL.FindSubmatch(page); b != nil {
		if x, err := url.Parse(string(b[1])); err == nil && x.Scheme == "http" && x.Hostname() == u.Hostname() {
			u = x
		}
	}
	c, err := u.Parse(string(m[2]))
	if err != nil || c.Scheme != "http" || c.Hostname() != u.Hostname() {
		return nil
	}
	return &router{control: c.String(), service: string(m[1]), client: client}
}

func fetch(ctx context.Context, client *http.Client, method, address string, body []byte, action string) ([]byte, int, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	if action != "" {
		r.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
		r.Header["SOAPAction"] = []string{`"` + action + `"`} // some routers want exactly these letters
	}
	w, err := client.Do(r)
	if err != nil {
		return nil, 0, err
	}
	defer w.Body.Close()
	data, err := io.ReadAll(io.LimitReader(w.Body, 256<<10))
	return data, w.StatusCode, err
}

// order returns the number of the error the router answers with, 0 if it has done it.
func (r *router) order(ctx context.Context, action, more string) (int, error) {
	body := `<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><u:` +
		action + ` xmlns:u="` + r.service + `">` + more + `</u:` + action + `></s:Body></s:Envelope>`
	answer, status, err := fetch(ctx, r.client, http.MethodPost, r.control, []byte(body), r.service+"#"+action)
	if err != nil {
		return 0, err
	}
	if status == http.StatusOK {
		return 0, nil
	}
	if m := errorCode.FindSubmatch(answer); m != nil {
		n, _ := strconv.Atoi(string(m[1]))
		return n, nil
	}
	return status, nil
}

// open lets UDP packets for this port through to this computer, for a while.
func (r *router) open(ctx context.Context, port int) error {
	ask := func(seconds int) (int, error) {
		return r.order(ctx, "AddPortMapping", fmt.Sprintf("<NewRemoteHost></NewRemoteHost><NewExternalPort>%d</NewExternalPort><NewProtocol>UDP</NewProtocol><NewInternalPort>%d</NewInternalPort>"+
			"<NewInternalClient>%s</NewInternalClient><NewEnabled>1</NewEnabled><NewPortMappingDescription>%s</NewPortMappingDescription><NewLeaseDuration>%d</NewLeaseDuration>", port, port, r.here, portName, seconds))
	}
	seconds := int(mapTime.Seconds())
	if r.lasting {
		seconds = 0
	}
	n, err := ask(seconds)
	if n == 725 { // OnlyPermanentLeasesSupported
		r.lasting = true
		n, err = ask(0)
	}
	if err == nil && n != 0 {
		err = fmt.Errorf("%w: %d", errRefuses, n)
	}
	return err
}

func (r *router) close(ctx context.Context, port int) {
	r.order(ctx, "DeletePortMapping", fmt.Sprintf("<NewRemoteHost></NewRemoteHost><NewExternalPort>%d</NewExternalPort><NewProtocol>UDP</NewProtocol>", port))
}

// listen takes the port of the bridge on the real network card of the computer. nil: it is not free, or there is none.
func (b *Bridge) listen() net.PacketConn {
	if b.options.Port == 0 {
		return nil
	}
	var l net.ListenConfig
	if m := service.FromContext[adapter.NetworkManager](b.ctx); m != nil {
		l.Control = m.AutoDetectInterfaceFunc()
	}
	c, err := l.ListenPacket(b.ctx, "udp4", "0.0.0.0:"+strconv.Itoa(b.options.Port))
	if err != nil {
		b.logger.Debug("home: port: ", err)
		return nil
	}
	return c
}

// keepPort looks after the port as long as the bridge runs.
func (b *Bridge) keepPort() {
	defer close(b.portDone)
	for b.ctx.Err() == nil {
		wait := portEvery
		if !b.lookAtPort() {
			wait = 20 * time.Second // there is no network now, or the panel does not answer
		}
		select {
		case <-b.ctx.Done():
		case <-b.portWake:
			select { // a new network needs a moment
			case <-time.After(300 * time.Millisecond):
			case <-b.ctx.Done():
			}
		case <-time.After(wait):
		}
	}
	if b.router != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		b.router.close(ctx, b.options.Port)
	}
}

// lookAtPort does what the people of this home want with the port and has the panel knock. false: try again soon.
func (b *Bridge) lookAtPort() bool {
	s, err := b.gate()
	if err != nil || int(s.here.Port()) != b.options.Port {
		b.setPort("", netip.AddrPort{}, false, err == nil) // another program has our port
		return err == nil
	}
	b.mu.Lock()
	want := b.limits.Open
	b.mu.Unlock()
	said := ""
	if want {
		if b.router == nil || b.router.here != s.here.Addr() {
			b.router, err = findRouter(b.ctx, s.here.Addr(), b.client)
		}
		if b.router != nil {
			if err = b.router.open(b.ctx, b.options.Port); err != nil {
				b.router = nil // perhaps another one answers the next time
			}
		}
		switch {
		case err == nil:
			said = "open"
		case errors.Is(err, errNoRouter):
			said = "none"
		default:
			said = "refused"
		}
		b.logger.Debug("home: router: ", said, " ", err)
	} else if b.router != nil {
		b.router.close(b.ctx, b.options.Port)
		b.router = nil
	}
	seen := s.seen(b.ctx, b.resolve)
	if !seen.IsValid() {
		b.setPort(said, netip.AddrPort{}, false, false)
		return false
	}
	at := netip.AddrPortFrom(seen.Addr(), uint16(b.options.Port)) // not the port that others see: that one is only open for them
	open, err := b.knock(s, at)
	b.setPort(said, at, open, err == nil)
	return err == nil
}

// knock asks the panel to send a packet to our port. We have never sent one to the panel from there, so it only arrives
// if the port is open for everybody.
func (b *Bridge) knock(s *socket, at netip.AddrPort) (bool, error) {
	word := make([]byte, 12)
	rand.Read(word)
	text := hex.EncodeToString(word)
	heard := make(chan struct{}, 1)
	s.listen(func(p []byte) bool {
		if !strings.HasPrefix(string(p), knockWord) {
			return false
		}
		if string(p[len(knockWord):]) == text {
			select {
			case heard <- struct{}{}:
			default:
			}
		}
		return true
	})
	if err := b.post(b.ctx, "/knock", map[string]string{"at": at.String(), "word": text}, nil); err != nil {
		if errors.Is(err, errRefused) { // an older panel
			err = nil
		}
		return false, err
	}
	select {
	case <-heard:
		return true, nil
	case <-time.After(knockWait):
	case <-b.ctx.Done():
	}
	return false, nil
}

func (b *Bridge) setPort(router string, at netip.AddrPort, open, known bool) {
	b.mu.Lock()
	b.routerSaid, b.at, b.reached, b.looked = router, at, open, known
	b.mu.Unlock()
	b.logger.Debug("home: port ", b.options.Port, " open: ", open)
}

func (b *Bridge) resolve(ctx context.Context, name string) (netip.Addr, error) {
	return lookup(ctx, b.dns, name)
}

func (b *Bridge) wakePort() {
	select {
	case b.portWake <- struct{}{}:
	default:
	}
}

// seen is the address of the socket as others see it.
func (s *socket) seen(ctx context.Context, resolve func(context.Context, string) (netip.Addr, error)) netip.AddrPort {
	if insideOnly {
		return s.here
	}
	w := s.ways(ctx, resolve)
	a := M.ParseSocksaddr(w[len(w)-1]).AddrPort()
	if len(w) == 1 && a.Addr().IsPrivate() { // nobody has answered
		return netip.AddrPort{}
	}
	return a
}

var insideOnly = false // tests have no internet
