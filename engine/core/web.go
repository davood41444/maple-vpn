package core

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/sagernet/sing-box/common/certificate"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
)

// Protect keeps a socket out of the VPN. Set by Android while the VPN is on.
var Protect func(fd uintptr) error

// Platform and System describe the device in the User-Agent, e.g. "android" and "14".
var Platform, System = runtime.GOOS, ""

func userAgent() string { return fmt.Sprintf("MapleVPN/%s (%s; %s)", Version, Platform, System) }

type client struct {
	hints  map[string][]string // host -> addresses, from the last profile: works when DNS lies
	direct bool                // around the VPN
	agent  string
	http   *http.Client
}

func newClient(hints map[string][]string, direct bool) *client {
	c := &client{hints: hints, direct: direct, agent: userAgent()}
	t := &http.Transport{DialContext: c.dial, ForceAttemptHTTP2: true, TLSHandshakeTimeout: 8 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second, MaxIdleConns: 4, IdleConnTimeout: 20 * time.Second, TLSClientConfig: &tls.Config{RootCAs: roots()}}
	c.http = &http.Client{Transport: t}
	return c
}

// roots: old phones do not know the newer certificate authorities, so Android uses the list inside the engine.
func roots() *x509.CertPool {
	if Platform != "android" {
		return nil
	}
	store, err := certificate.NewStore(context.Background(), log.NewNOPFactory().Logger(), option.CertificateOptions{Store: C.CertificateStoreMozilla})
	if err != nil {
		return nil
	}
	return store.Pool()
}

func (c *client) dialer() *net.Dialer {
	d := &net.Dialer{Timeout: 6 * time.Second, KeepAlive: 20 * time.Second}
	if c.direct && Protect != nil {
		protect := Protect
		d.Control = func(network, address string, conn syscall.RawConn) error {
			var err error
			if cerr := conn.Control(func(fd uintptr) { err = protect(fd) }); cerr != nil {
				return cerr
			}
			return err
		}
	}
	return d
}

func (c *client) dial(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	d := c.dialer()
	if _, err = netip.ParseAddr(host); err == nil {
		return d.DialContext(ctx, network, address)
	}
	tried := map[string]bool{}
	var last error = errors.New("no address for " + host)
	for _, source := range []func(context.Context, string) []string{c.system, c.hinted, c.overHTTPS} {
		var fresh []string
		for _, ip := range source(ctx, host) {
			if !tried[ip] && len(fresh) < 3 {
				tried[ip] = true
				fresh = append(fresh, ip)
			}
		}
		for _, ip := range fresh {
			conn, err := d.DialContext(ctx, network, net.JoinHostPort(ip, port))
			if err == nil {
				return conn, nil
			}
			last = err
			if ctx.Err() != nil {
				return nil, last
			}
		}
	}
	return nil, last
}

func (c *client) system(ctx context.Context, host string) (out []string) {
	if c.direct && Protect != nil {
		return nil // the phone's resolver would answer through the VPN
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	ips, _ := net.DefaultResolver.LookupNetIP(ctx, "ip4", host)
	for _, ip := range ips {
		if ip = ip.Unmap(); usable(ip, !c.direct) {
			out = append(out, ip.String())
		}
	}
	return
}

// usable: blocked names resolve to private addresses in Iran (10.10.34.x).
func usable(ip netip.Addr, tunnel bool) bool {
	if tunnel && netip.MustParsePrefix("198.18.0.0/15").Contains(ip) {
		return true // our own placeholder addresses while the VPN is on
	}
	return ip.IsValid() && ip.IsGlobalUnicast() && !ip.IsPrivate()
}

func (c *client) hinted(ctx context.Context, host string) []string { return c.hints[host] }

func (c *client) overHTTPS(ctx context.Context, host string) []string {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	servers := []string{"8.8.8.8", "1.1.1.1", "8.8.4.4"}
	answers := make(chan []string, len(servers))
	plain := &http.Client{Transport: &http.Transport{DialContext: c.dialer().DialContext, DisableKeepAlives: true, TLSClientConfig: &tls.Config{RootCAs: roots()}}}
	for _, server := range servers {
		go func() {
			path := "/resolve"
			if server == "1.1.1.1" {
				path = "/dns-query"
			}
			req, _ := http.NewRequestWithContext(ctx, "GET", "https://"+server+path+"?type=A&name="+url.QueryEscape(host), nil)
			req.Header.Set("Accept", "application/dns-json")
			var out []string
			if resp, err := plain.Do(req); err == nil {
				var body struct {
					Answer []struct {
						Type int    `json:"type"`
						Data string `json:"data"`
					}
				}
				json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&body)
				resp.Body.Close()
				for _, a := range body.Answer {
					if ip, err := netip.ParseAddr(a.Data); err == nil && a.Type == 1 && usable(ip, false) {
						out = append(out, a.Data)
					}
				}
			}
			answers <- out
		}()
	}
	for range servers {
		if out := <-answers; len(out) > 0 {
			return out
		}
	}
	return nil
}

type statusError int

func (e statusError) Error() string { return fmt.Sprintf("http %d", int(e)) }

func (c *client) do(ctx context.Context, method, address string, body []byte, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.agent)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return nil, statusError(resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

func isJSON(b []byte) bool {
	return strings.HasPrefix(strings.TrimSpace(string(b)), "{") && json.Valid(b)
}
