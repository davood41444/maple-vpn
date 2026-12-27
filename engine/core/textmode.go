package core

import (
	"encoding/json"
	"errors"
	"regexp"

	"github.com/sagernet/sing-box/protocol/dnsline"
)

// TextWay is the emergency mode: messages travel in DNS questions (package dnsline), for days when the country is cut off
// and no other path is open. It has to be on the device before such a day.
type TextWay struct {
	Domain    string          `json:"domain"`
	Key       string          `json:"key"`
	Resolvers []string        `json:"resolvers,omitempty"` // more DNS servers to try, besides those below
	Door      json.RawMessage `json:"door"`                // the outbound with which our server lets this user in
}

var (
	domainName = regexp.MustCompile(`^([a-z0-9-]{1,63}\.)+[a-z0-9-]{2,63}$`)
	hexKey     = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

func (t *TextWay) valid() bool {
	return t != nil && domainName.MatchString(t.Domain) && hexKey.MatchString(t.Key) && t.door() != nil
}

func (t *TextWay) door() map[string]any {
	var d map[string]any
	if json.Unmarshal(t.Door, &d) != nil || d["type"] != "shadowsocks" {
		return nil
	}
	withoutFiles(d, "")
	return d
}

// publicDNS are well-known DNS servers, first some inside of Iran. One that does not lead to our server costs a packet.
var publicDNS = []string{
	"178.22.122.100", "185.51.200.2", // Shecan
	"78.157.42.100", "78.157.42.101", // Electro
	"10.202.10.202", "10.202.10.102", // 403
	"10.202.10.10", "10.202.10.11", // Radar
	"185.55.226.26", "185.55.225.25", // Begzar
	"217.218.127.127", "217.218.155.155", // Telecommunication Infrastructure Company
	"85.15.1.14", "85.15.1.15", // Shatel
	"8.8.8.8", "8.8.4.4", "1.1.1.1", "9.9.9.9", "208.67.222.222", "4.2.2.4",
}

// What travels through DNS. Everything else goes around the VPN: Iranian sites work on such a day, and nothing else may
// use up the little room there is.
var (
	textNames = []string{"telegram.org", "telegram.me", "t.me", "whatsapp.net", "whatsapp.com", "signal.org"}
	textNets  = []string{"149.154.160.0/20", "91.108.4.0/22", "91.108.8.0/22", "91.108.12.0/22", "91.108.16.0/22", "91.108.20.0/22",
		"91.108.56.0/22", "91.105.192.0/23", "185.76.151.0/24"} // Telegram connects to addresses
	heavyNames = `^(mmg|pps|static|media[\w.-]*)\.(cdn\.)?whatsapp\.(net|com)$|^(cdn[\w-]*|updates|sfu[\w.-]*)\.(voip\.)?signal\.org$` // pictures, videos, calls
)

// textConfig rebuilds the configuration c of a profile for the emergency mode. The device's side of it stays.
func textConfig(c map[string]any, t *TextWay) error {
	if !t.valid() {
		return errors.New("no emergency mode")
	}
	door := t.door()
	door["tag"], door["detour"] = "auto", "line"
	c["outbounds"] = []any{door,
		map[string]any{"type": dnsline.Type, "tag": "line", "domain": t.Domain, "key": t.Key, "resolvers": append(append([]string{}, t.Resolvers...), publicDNS...)},
		map[string]any{"type": "direct", "tag": "direct"}}
	messages := map[string]any{"type": "logical", "mode": "or", "rules": []any{
		map[string]any{"domain_suffix": textNames}, map[string]any{"ip_cidr": textNets}}}
	c["dns"] = map[string]any{
		"servers": []any{map[string]any{"tag": "fakeip", "type": "fakeip", "inet4_range": "198.18.0.0/15"}, map[string]any{"tag": "local", "type": "local"}},
		"rules": []any{
			map[string]any{"domain_suffix": textNames, "query_type": []any{"A", "AAAA"}, "server": "fakeip"},
			map[string]any{"domain_suffix": textNames, "action": "reject"}},
		"final": "local", "strategy": "ipv4_only"}
	c["route"] = map[string]any{
		"auto_detect_interface": true, "final": "direct", "default_domain_resolver": map[string]any{"server": "local", "strategy": "ipv4_only"},
		"rules": []any{
			map[string]any{"port": 53, "action": "hijack-dns"},
			map[string]any{"domain_regex": []any{heavyNames}, "action": "reject"},
			map[string]any{"type": "logical", "mode": "and", "action": "reject", "rules": []any{map[string]any{"network": "udp"}, messages}},
			with(messages, "outbound", "auto")}}
	return nil
}

func with(m map[string]any, key string, value any) map[string]any {
	out := map[string]any{key: value}
	for k, v := range m {
		out[k] = v
	}
	return out
}
