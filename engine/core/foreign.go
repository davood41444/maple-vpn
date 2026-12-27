package core

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Links to servers of other people: vless, vmess, trojan, ss, hysteria2, tuic. There is no panel behind them, so the
// profile is made here, and the "link" that the apps keep is the text of these links, one per line.

var (
	shareLink = regexp.MustCompile(`(?i)(?:^|[^a-z0-9+.-])((?:vless|vmess|trojan|ss|hysteria2|hy2|tuic)://[^\s"'<>\x{200c}\x{200f}]+)`)
	blob      = regexp.MustCompile(`^[A-Za-z0-9+/_=\s-]{24,}$`)
	uuidText  = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)
	hostText  = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._-]{0,251}[A-Za-z0-9])?$`)
	shortID   = regexp.MustCompile(`^([0-9a-fA-F]{2}){0,8}$`)
	portRange = regexp.MustCompile(`^\d{1,5}([-:]\d{1,5})?$`)
	errKind   = errors.New("unknown kind of link")
)

const (
	maxServers = 40
	foreign    = "other" // the "site" of all of them: we do not know where they are
)

// The same list as in the panel (maple.py), for people who do not use ours.
var localSites = []string{"ir", "xn--mgba3a4f16a", "digikala.com", "digistyle.com", "aparat.com", "filimo.com", "torob.com", "sheypoor.com",
	"snapp.cab", "snapp.site", "snapp.doctor", "tapsi.cab", "eitaa.com", "bale.ai", "zarinpal.com", "mydigipay.com",
	"varzesh3.com", "telewebion.com", "bamilo.com", "alibaba.ir", "technolife.com", "shatelland.com"}

// foreignLinks finds the links that we can use in a text. A text that is base64 as a whole, as subscriptions are, is read too.
func foreignLinks(text string) (links []string) {
	if len(text) > 256<<10 {
		return nil
	}
	if blob.MatchString(text) {
		if b, err := unbase64(strings.Join(strings.Fields(text), "")); err == nil {
			text = string(b)
		}
	}
	for _, m := range shareLink.FindAllStringSubmatch(text, -1) {
		link := m[1]
		if _, _, err := foreignServer(link, "x"); err != nil {
			link = strings.TrimRight(link, ".,;)]}") // the end of a sentence
			if _, _, err = foreignServer(link, "x"); err != nil {
				continue
			}
		}
		if len(links) < maxServers && !slices.Contains(links, link) {
			links = append(links, link)
		}
	}
	return links
}

func isForeign(link string) bool { return link != "" && !strings.HasPrefix(link, "https://") }

// foreignProfile is what the panel would send, for the servers of somebody else.
func foreignProfile(text string) (*Profile, error) {
	var outs, paths []any
	name := ""
	links := foreignLinks(text)
	for i, link := range links {
		tag := fmt.Sprintf("server-%d", i+1)
		parts, title, err := foreignServer(link, tag)
		if err != nil {
			return nil, err
		}
		if len(links) == 1 {
			name = title
		}
		for _, p := range parts {
			outs = append(outs, p)
		}
		paths = append(paths, m{"tag": tag, "site": foreign})
	}
	if len(paths) == 0 {
		return nil, errors.New("link")
	}
	site := map[string]string{"en": "another server", "fa": "سرور دیگر", "az": "başqa server", "tr": "başka sunucu", "ru": "другой сервер", "zh": "其他服务器"}
	if name != "" {
		site = map[string]string{"en": name, "fa": name}
	}
	outs = append(outs, m{"type": "smart", "tag": "auto", "paths": paths}, m{"type": "direct", "tag": "direct"})
	config, err := json.Marshal(m{
		"dns": m{"servers": []any{m{"tag": "fakeip", "type": "fakeip", "inet4_range": "198.18.0.0/15"},
			m{"tag": "remote", "type": "tcp", "server": "8.8.8.8", "detour": "auto"}, m{"tag": "local", "type": "local"}},
			"rules": []any{m{"query_type": []string{"A", "AAAA"}, "server": "fakeip"}}, "final": "remote", "strategy": "ipv4_only"},
		"inbounds": []any{m{"type": "tun", "tag": "tun-in", "address": []string{"172.19.0.1/30"}, "mtu": 1400, "auto_route": true,
			"strict_route": true, "stack": "mixed"}},
		"outbounds": outs,
		"route": m{"auto_detect_interface": true, "final": "auto",
			"default_domain_resolver": m{"server": "local", "strategy": "ipv4_only"},
			"rules": []any{m{"action": "sniff"}, m{"protocol": "dns", "action": "hijack-dns"}, m{"protocol": "quic", "action": "reject"},
				m{"ip_is_private": true, "outbound": "direct"}}},
	})
	host, _ := outs[0].(m)["server"].(string)
	return &Profile{V: 1, Name: name, Host: host, Foreign: true, Sites: map[string]map[string]string{foreign: site}, Local: localSites,
		Config: config, Fetched: time.Now().Unix()}, err
}

func storeForeign(dir, text string) (p *Profile, changed bool, err error) {
	if p, err = foreignProfile(text); err != nil {
		return nil, false, errors.New("link")
	}
	old := lastOf(dir, text)
	p.Config = compact(p.Config)
	changed = old == nil || string(old.Config) != string(p.Config)
	return p, changed && isCurrent(dir, text), store(dir, text, p)
}

type m = map[string]any

// foreignServer turns one link into the outbound "tag", and the name that its owner gave it.
func foreignServer(link, tag string) (parts []m, name string, err error) {
	scheme, rest, _ := strings.Cut(link, "://")
	scheme = strings.ToLower(scheme)
	rest, title, _ := strings.Cut(rest, "#")
	if t, err := url.PathUnescape(title); err == nil {
		title = t
	}
	if scheme == "vmess" {
		if b, err := unbase64(strings.TrimRight(rest, "/")); err == nil {
			return vmessJSON(b, tag)
		}
	}
	if scheme == "ss" && !strings.Contains(rest, "@") { // the old form: all of it is base64
		body, query, asked := strings.Cut(rest, "?")
		b, err := unbase64(strings.TrimRight(body, "/"))
		if err != nil {
			return nil, "", errKind
		}
		at := strings.LastIndex(string(b), "@")
		if at < 0 {
			return nil, "", errKind
		}
		rest = base64.RawURLEncoding.EncodeToString(b[:at]) + string(b[at:])
		if asked {
			rest += "?" + query
		}
	}
	u, err := url.Parse(scheme + "://" + rest)
	if err != nil || u.User == nil {
		return nil, "", errKind
	}
	port, _ := strconv.Atoi(u.Port())
	if port == 0 && (scheme == "hysteria2" || scheme == "hy2") {
		port = 443
	}
	out, err := reach(tag, u.Hostname(), port)
	if err != nil {
		return nil, "", err
	}
	q := u.Query()
	user := u.User.Username()
	secret, _ := u.User.Password()
	whole := user
	if secret != "" {
		whole += ":" + secret
	}
	switch scheme {
	case "vless":
		out["type"], out["uuid"] = "vless", user
		if e := q.Get("encryption"); !uuidText.MatchString(user) || e != "" && e != "none" {
			return nil, "", errKind
		}
		if strings.HasPrefix(q.Get("flow"), "xtls-rprx-vision") {
			out["flow"] = "xtls-rprx-vision"
		} else if q.Get("flow") != "" {
			return nil, "", errKind
		}
	case "vmess":
		out["type"], out["uuid"], out["security"] = "vmess", user, "auto"
		if !uuidText.MatchString(user) {
			return nil, "", errKind
		}
	case "trojan":
		out["type"], out["password"] = "trojan", whole
		if q.Get("security") == "" {
			q.Set("security", "tls")
		}
	case "ss":
		if secret == "" {
			if b, err := unbase64(user); err == nil {
				user, secret, _ = strings.Cut(string(b), ":")
			}
		}
		user = strings.ToLower(user)
		if secret == "" || !shadowsocksMethod[user] {
			return nil, "", errKind
		}
		if strings.HasPrefix(user, "2022-") { // one bad key would keep the engine from starting at all
			size := 32
			if strings.Contains(user, "128") {
				size = 16
			}
			for _, key := range strings.Split(secret, ":") {
				if b, err := base64.StdEncoding.DecodeString(key); err != nil || len(b) != size {
					return nil, "", errKind
				}
			}
		}
		out["type"], out["method"], out["password"] = "shadowsocks", user, secret
		if plugin, options, _ := strings.Cut(q.Get("plugin"), ";"); plugin != "" {
			if plugin == "simple-obfs" {
				plugin = "obfs-local"
			}
			if plugin != "obfs-local" && plugin != "v2ray-plugin" { // these two are a part of the engine
				return nil, "", errKind
			}
			out["plugin"], out["plugin_opts"] = plugin, options
		}
		return []m{out}, clean(title), nil
	case "hysteria2", "hy2":
		out["type"], out["password"] = "hysteria2", whole
		if o := q.Get("obfs"); o == "salamander" {
			out["obfs"] = m{"type": o, "password": q.Get("obfs-password")}
		} else if o != "" && o != "none" {
			return nil, "", errKind
		}
		if ports := q.Get("mport"); ports != "" {
			var list []string
			for _, p := range strings.Split(ports, ",") {
				if !portRange.MatchString(p) {
					return nil, "", errKind
				}
				from, to, isRange := strings.Cut(strings.Replace(p, "-", ":", 1), ":")
				if !isRange {
					to = from
				}
				list = append(list, from+":"+to)
			}
			out["server_ports"] = list
		}
		out["tls"] = plainTLS(q, u.Hostname())
		return []m{out}, clean(title), nil
	case "tuic":
		out["type"], out["uuid"], out["password"] = "tuic", user, secret
		if !uuidText.MatchString(user) {
			return nil, "", errKind
		}
		if c := q.Get("congestion_control"); c == "bbr" || c == "cubic" || c == "new_reno" {
			out["congestion_control"] = c
		}
		if q.Get("udp_relay_mode") == "quic" {
			out["udp_relay_mode"] = "quic"
		}
		t := plainTLS(q, u.Hostname())
		if t["alpn"] == nil {
			t["alpn"] = []string{"h3"}
		}
		out["tls"] = t
		return []m{out}, clean(title), nil
	default:
		return nil, "", errKind
	}
	parts, err = wrap(out, q, u.Hostname())
	return parts, clean(title), err
}

var shadowsocksMethod = map[string]bool{"aes-128-gcm": true, "aes-192-gcm": true, "aes-256-gcm": true, "chacha20-ietf-poly1305": true,
	"xchacha20-ietf-poly1305": true, "2022-blake3-aes-128-gcm": true, "2022-blake3-aes-256-gcm": true, "2022-blake3-chacha20-poly1305": true}

// vmessJSON reads the form that v2rayN made common: a JSON object with short names. Its numbers may be texts.
func vmessJSON(b []byte, tag string) ([]m, string, error) {
	var o map[string]any
	if json.Unmarshal(b, &o) != nil {
		return nil, "", errKind
	}
	s := func(key string) string {
		switch v := o[key].(type) {
		case string:
			return strings.TrimSpace(v)
		case float64:
			return strconv.Itoa(int(v))
		}
		return ""
	}
	port, _ := strconv.Atoi(s("port"))
	host := strings.Trim(s("add"), "[]")
	out, err := reach(tag, host, port)
	if err != nil || !uuidText.MatchString(s("id")) {
		return nil, "", errKind
	}
	out["type"], out["uuid"], out["security"] = "vmess", s("id"), "auto"
	switch c := s("scy"); c {
	case "aes-128-gcm", "chacha20-poly1305", "none", "zero":
		out["security"] = c
	}
	if a, _ := strconv.Atoi(s("aid")); a > 0 && a < 65536 {
		out["alter_id"] = a
	}
	q := url.Values{}
	for from, to := range map[string]string{"net": "type", "type": "headerType", "host": "host", "path": "path", "tls": "security", "sni": "sni", "alpn": "alpn", "fp": "fp", "insecure": "insecure"} {
		q.Set(to, s(from))
	}
	if q.Get("type") == "grpc" {
		q.Set("serviceName", s("path"))
	}
	parts, err := wrap(out, q, host)
	return parts, clean(s("ps")), err
}

// reach is the beginning of an outbound: where the server is.
func reach(tag, host string, port int) (m, error) {
	if port < 1 || port > 65535 || net.ParseIP(host) == nil && !hostText.MatchString(host) {
		return nil, errKind
	}
	return m{"tag": tag, "server": host, "server_port": port}, nil
}

func plainTLS(q url.Values, host string) m {
	t := m{"enabled": true}
	if name := first(q.Get("sni"), q.Get("peer"), host); name != "" {
		t["server_name"] = name
	}
	if yes(q, "insecure", "allowInsecure", "allow_insecure") {
		t["insecure"] = true
	}
	if a := q.Get("alpn"); a != "" {
		t["alpn"] = strings.Split(a, ",")
	}
	return t
}

// wrap adds the encryption and the transport that vless, vmess and trojan have in common.
func wrap(out m, q url.Values, host string) ([]m, error) {
	var secure m
	switch q.Get("security") {
	case "", "none":
	case "tls", "reality":
		secure = plainTLS(q, first(strings.Split(q.Get("host"), ",")[0], host))
		print := q.Get("fp")
		switch print {
		case "firefox", "edge", "safari", "ios", "android", "360", "qq", "random", "randomized":
		default:
			print = "chrome"
		}
		secure["utls"] = m{"enabled": true, "fingerprint": print}
		if q.Get("security") == "reality" {
			key, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(q.Get("pbk"), "="))
			if err != nil || len(key) != 32 || !shortID.MatchString(q.Get("sid")) {
				return nil, errKind
			}
			secure["reality"] = m{"enabled": true, "public_key": base64.RawURLEncoding.EncodeToString(key), "short_id": q.Get("sid")}
		}
	default:
		return nil, errKind
	}
	name, path := strings.Split(q.Get("host"), ",")[0], first(q.Get("path"), "/")
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	kind := q.Get("type")
	switch kind {
	case "", "tcp", "raw":
		if q.Get("headerType") == "http" {
			if secure != nil {
				return nil, errKind
			}
			t := m{"type": "http", "method": "GET", "path": path}
			if name != "" {
				t["host"] = strings.Split(q.Get("host"), ",")
			}
			out["transport"] = t
		}
	case "ws":
		t := m{"type": "ws"}
		if u, err := url.Parse(path); err == nil && u.Query().Get("ed") != "" { // Xray's way to ask for early data
			if n, err := strconv.Atoi(u.Query().Get("ed")); err == nil && n > 0 && n <= 8192 {
				t["max_early_data"], t["early_data_header_name"] = n, "Sec-WebSocket-Protocol"
			}
			rest := u.Query()
			rest.Del("ed")
			u.RawQuery = rest.Encode()
			path = u.String()
		}
		t["path"] = path
		if name != "" {
			t["headers"] = m{"Host": name}
		}
		out["transport"] = t
	case "httpupgrade":
		t := m{"type": "httpupgrade", "path": path}
		if name != "" {
			t["host"] = name
		}
		out["transport"] = t
	case "http", "h2":
		t := m{"type": "http", "path": path}
		if name != "" {
			t["host"] = strings.Split(q.Get("host"), ",")
		}
		out["transport"] = t
	case "grpc":
		if q.Get("mode") == "multi" {
			return nil, errKind
		}
		out["transport"] = m{"type": "grpc", "service_name": q.Get("serviceName")}
	case "xhttp", "splithttp":
		if mode := q.Get("mode"); mode != "" && mode != "auto" && mode != "packet-up" {
			return nil, errKind
		}
		tag := out["tag"].(string)
		line := m{"type": "xhttp", "tag": tag + "-line", "server": out["server"], "server_port": out["server_port"], "uri": path}
		if name != "" {
			line["host"] = name
		}
		if secure != nil {
			delete(secure, "alpn")
			line["tls"] = secure
		}
		out["detour"] = tag + "-line"
		return []m{out, line}, nil
	default: // kcp, quic: the engine cannot do them
		return nil, errKind
	}
	if secure != nil {
		if kind == "ws" || kind == "httpupgrade" { // a browser's "hello" would offer HTTP/2 too, and these need HTTP/1.1
			secure["alpn"] = []string{"http/1.1"}
		}
		out["tls"] = secure
	}
	return []m{out}, nil
}

func yes(q url.Values, keys ...string) bool {
	for _, k := range keys {
		if v := q.Get(k); v == "1" || strings.EqualFold(v, "true") {
			return true
		}
	}
	return false
}

func first(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// clean keeps a name short, and free of signs that would disturb the text around it.
func clean(name string) string {
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == unicode.ReplacementChar || unicode.Is(unicode.Bidi_Control, r) {
			return -1
		}
		return r
	}, name))
	if r := []rune(name); len(r) > 40 {
		name = strings.TrimSpace(string(r[:39])) + "…"
	}
	return name
}

func unbase64(s string) ([]byte, error) {
	s = strings.TrimRight(strings.NewReplacer("-", "+", "_", "/", "%3D", "", "%3d", "").Replace(s), "=")
	return base64.RawStdEncoding.DecodeString(s)
}
