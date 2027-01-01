package smart

import (
	"encoding/json"
	"strings"
	"time"
)

type PathStatus struct {
	Tag    string `json:"tag"`
	Site   string `json:"site"`
	Alive  bool   `json:"alive"`
	Closed bool   `json:"closed,omitempty"` // no answer several times in a row; without it, not alive only means: no answer last time
	Active bool   `json:"active,omitempty"`
	Helps  bool   `json:"helps,omitempty"` // carries connections next to the active path: see spread.go
	Ping   int    `json:"ping,omitempty"`  // ms
	Speed  int    `json:"speed,omitempty"` // KB/s in the last test, which is short: good for comparing paths only
	Real   int    `json:"real,omitempty"`  // KB/s of the fastest real download lately
	Rest   bool   `json:"rest,omitempty"`  // went bad recently, not used for now
	Down   int64  `json:"down"`
	Up     int64  `json:"up"`
	Seen   int64  `json:"seen,omitempty"` // unix time of the last test
}

type Status struct {
	State    string       `json:"state"`            // starting, on, searching
	Moving   bool         `json:"moving,omitempty"` // on, but about to change to another path
	Path     string       `json:"path,omitempty"`
	Kind     string       `json:"kind,omitempty"` // the protocol of Path, for people. "home" is a bridge at somebody's home
	Site     string       `json:"site,omitempty"`
	Ping     int          `json:"ping,omitempty"`
	Since    int64        `json:"since,omitempty"`
	Down     int64        `json:"down"`
	Up       int64        `json:"up"`
	Tests    int64        `json:"tests"` // bytes spent on tests
	Conns    int          `json:"conns"`
	Switches int          `json:"switches"`
	Net      string       `json:"net"`
	Prefer   string       `json:"prefer,omitempty"`
	Paths    []PathStatus `json:"paths"`
	Events   []Event      `json:"events,omitempty"`
}

func (s *Smart) Status(events bool) Status {
	net := s.netKind()
	s.mu.Lock()
	defer s.mu.Unlock()
	st := Status{State: s.state, Tests: s.probed.Load(), Conns: len(s.conns), Switches: s.switches, Net: net, Prefer: s.prefer}
	if s.active != nil {
		st.Path, st.Site, st.Since = s.active.Tag, s.active.Site, s.since.Unix()
		st.Ping = int(s.active.rtt.Milliseconds())
		st.Kind = s.kind(s.active)
	}
	now := s.ms()
	st.Moving = s.state == "on" && (s.leaving > 0 || s.movedAt > 0 && now-s.movedAt < arriving && s.active.lastRx.Load() <= s.movedAt)
	for _, p := range s.paths {
		ps := PathStatus{Tag: p.Tag, Site: p.Site, Alive: p.alive, Closed: !p.alive && p.misses >= closedAfter, Active: p == s.active, Ping: int(p.rtt.Milliseconds()),
			Rest: time.Now().Before(p.benched), Down: p.rx.Load(), Up: p.tx.Load()}
		ps.Helps = s.options.Spread && p != s.active && p.lastRx.Load() > 0 && now-p.lastRx.Load() < helpsFor
		if p.secs > 0 && !p.guess {
			ps.Speed = int(testBytes / p.secs / 1000)
		}
		if time.Since(p.topAt) < 2*topAge {
			ps.Real = int(p.top / 1000)
		}
		if !p.seen.IsZero() {
			ps.Seen = p.seen.Unix()
		}
		st.Down += ps.Down
		st.Up += ps.Up
		st.Paths = append(st.Paths, ps)
	}
	if events {
		st.Events = append(st.Events, s.events...)
	}
	return st
}

// StatusJSON is what the user interfaces poll.
func StatusJSON(events bool) string {
	s := Current()
	if s == nil {
		return `{"state":"off"}`
	}
	b, _ := json.Marshal(s.Status(events))
	return string(b)
}

// arriving: so many ms after a change the new path counts as in use even when nothing has come over it yet.
const arriving = 1500

// moving tells the user interface that the path in use is being left, +1, and that this is over, -1.
func (s *Smart) moving(n int) {
	s.mu.Lock()
	s.leaving += n
	s.mu.Unlock()
	changed()
}

func (s *Smart) moves(f func()) {
	s.moving(1)
	defer s.moving(-1)
	f()
}

var kinds = map[string]string{"vless": "VLESS", "vmess": "VMess", "trojan": "Trojan", "shadowsocks": "Shadowsocks", "hysteria2": "Hysteria2", "hysteria": "Hysteria",
	"tuic": "TUIC", "anytls": "AnyTLS", "shadowtls": "ShadowTLS", "socks": "SOCKS", "http": "HTTP", "ssh": "SSH", "wireguard": "WireGuard", "xhttp": "VLESS"}

// kind is what p uses, by the name that people know it by. Call with s.mu held.
func (s *Smart) kind(p *path) string {
	if s.manager != nil {
		for _, name := range p.out.Dependencies() {
			if line, loaded := s.manager.Outbound(name); loaded {
				switch line.Type() {
				case "warp":
					return "WARP"
				case "home":
					return "home"
				}
			}
		}
	}
	kind := p.out.Type()
	if kind == "vless" || kind == "xhttp" {
		if strings.Contains(p.Tag, "reality") {
			return "Reality"
		}
		if strings.Contains(p.Tag, "cdn") {
			return "Cloudflare"
		}
	}
	if name, known := kinds[kind]; known {
		return name
	}
	return kind
}
