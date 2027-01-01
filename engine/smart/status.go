package smart

import (
	"encoding/json"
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
	State    string       `json:"state"` // starting, on, searching
	Path     string       `json:"path,omitempty"`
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
	}
	now := s.ms()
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
