package core

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Profile is what the panel sends to our app (app.json). Config is a complete sing-box configuration.
type Profile struct {
	V       int                          `json:"v"`
	Name    string                       `json:"name"`
	Used    int64                        `json:"used"`
	Quota   int64                        `json:"quota"`
	Expire  int64                        `json:"expire"`
	Prefer  string                       `json:"prefer"`
	Hosts   map[string][]string          `json:"hosts"`
	Mirrors []string                     `json:"mirrors"`
	Sites   map[string]map[string]string `json:"sites"`
	Local   []string                     `json:"local"` // names that work better without the VPN: Iranian sites
	Notice  map[string]string            `json:"notice"`
	Update  string                       `json:"update"`
	// Telegram is a link that gives Telegram a way of its own, for when no path is open. Not for everybody.
	Telegram string `json:"telegram,omitempty"`
	// Text is the emergency mode, not for everybody. The windows only hear whether there is one: HasText.
	Text    *TextWay        `json:"text,omitempty"`
	HasText bool            `json:"has_text,omitempty"`
	Foreign bool            `json:"foreign,omitempty"` // the servers of somebody else, see foreign.go
	Config  json.RawMessage `json:"config,omitempty"`
	// Paths are the names in Config, for the windows only: the user can choose one before the first connection.
	Paths   []PathName `json:"paths,omitempty"`
	Fetched int64      `json:"fetched"`        // 0: get it again soon
	By      string     `json:"by,omitempty"`   // the version of the app that fetched it: a newer one is told more
	Host    string     `json:"host,omitempty"` // of somebody else's server, for those without a name
}

// PathName is what a window may know about a path that has not been used yet.
type PathName struct {
	Tag  string `json:"tag"`
	Site string `json:"site"`
}

const profileName = "profile.json"

// telegramLink is the only kind of link that the app hands to another program.
var telegramLink = regexp.MustCompile(`^tg://webproxy\?server=[a-z0-9-]+(\.[a-z0-9-]+)+&secret=(dd)?[0-9a-f]{32}$`)

func LoadProfile(dir string) (*Profile, error) {
	b, err := os.ReadFile(filepath.Join(dir, profileName))
	if err != nil {
		return nil, err
	}
	p := &Profile{}
	if err = json.Unmarshal(b, p); err != nil {
		return nil, err
	}
	if len(p.Config) == 0 {
		return nil, errors.New("empty profile")
	}
	p.age()
	return p, nil
}

// age: after an update of the app its settings count as old.
func (p *Profile) age() {
	if p.By != Version && !p.Foreign {
		p.Fetched = 0
	}
}

// Fetch downloads the profile of a subscription and keeps it. changed tells whether the connection settings differ from
// the stored ones. Errors are short codes for the user interface: link, disabled, network, server.
func Fetch(dir, base string, direct bool) (p *Profile, changed bool, err error) {
	if isForeign(base) {
		return storeForeign(dir, base)
	}
	old := lastOf(dir, base)
	addresses := []string{base}
	var hints map[string][]string
	if old != nil {
		hints = old.Hosts
		if u, err := url.Parse(base); err == nil {
			for _, m := range old.Mirrors {
				addresses = append(addresses, strings.TrimRight(m, "/")+u.Path)
			}
		}
	}
	if hints == nil {
		if p, _ := LoadProfile(dir); p != nil { // the panel may be the same
			hints = p.Hosts
		}
	}
	c := newClient(hints, direct)
	defer c.http.CloseIdleConnections()
	var body []byte
	for _, a := range addresses {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		body, err = c.do(ctx, "GET", a+"/app.json", nil, 4<<20)
		cancel()
		if err == nil && !isJSON(body) {
			err = errors.New("no json")
		}
		if err == nil {
			break
		}
		var status statusError
		if errors.As(err, &status) && (status == http.StatusNotFound || status == http.StatusForbidden) {
			break // the panel itself said no
		}
	}
	if err != nil {
		var status statusError
		switch {
		case errors.As(err, &status) && status == http.StatusNotFound:
			return nil, false, errors.New("link")
		case errors.As(err, &status) && status == http.StatusForbidden:
			return nil, false, errors.New("disabled")
		case errors.As(err, &status):
			return nil, false, errors.New("server")
		}
		return nil, false, errors.New("network")
	}
	if p, err = accept(body); err != nil {
		return nil, false, err
	}
	changed = old == nil || string(old.Config) != string(p.Config)
	return p, changed && isCurrent(dir, base), store(dir, base, p)
}

// accept reads the answer of a panel.
func accept(body []byte) (*Profile, error) {
	p := &Profile{}
	if err := json.Unmarshal(body, p); err != nil || len(p.Config) == 0 {
		return nil, errors.New("server")
	}
	if !telegramLink.MatchString(p.Telegram) {
		p.Telegram = ""
	}
	if !p.Text.valid() {
		p.Text = nil
	}
	p.HasText = p.Text != nil
	p.Config, p.Fetched, p.By = compact(p.Config), time.Now().Unix(), Version
	return p, nil
}

// Public is what the window or the screen may know: everything but the access to the servers.
func (p *Profile) Public() *Profile {
	q := *p
	q.Paths = pathNames(p.Config)
	q.Config, q.Text = nil, nil
	return &q
}

func pathNames(config json.RawMessage) []PathName {
	var c struct {
		Outbounds []struct {
			Type  string     `json:"type"`
			Paths []PathName `json:"paths"`
		} `json:"outbounds"`
	}
	if json.Unmarshal(config, &c) == nil {
		for _, o := range c.Outbounds {
			if o.Type == "smart" {
				return o.Paths
			}
		}
	}
	return nil
}

func compact(raw json.RawMessage) json.RawMessage {
	var v any
	if json.Unmarshal(raw, &v) == nil {
		if b, err := json.Marshal(v); err == nil {
			return b
		}
	}
	return raw
}

// writeFile replaces a file in one step, so that a crash never leaves half a file.
func writeFile(name string, b []byte) error {
	tmp := name + ".new"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, name)
}

// Choices are the settings of the user.
type Choices struct {
	Prefer    string // a site or path to favour, "" = automatic
	LocalSkip bool   // Profile.Local goes around the VPN
	Text      bool   // the emergency mode, see TextWay
}

// BuildConfig adds what only this device knows to the configuration of the profile.
func BuildConfig(dir string, choices Choices) (string, error) {
	p, err := LoadProfile(dir)
	if err != nil {
		return "", err
	}
	var c map[string]any
	if err = json.Unmarshal(p.Config, &c); err != nil {
		return "", err
	}
	tame(c)
	prefer := choices.Prefer
	if prefer == "" {
		prefer = p.Prefer
	}
	if choices.Text {
		if err = textConfig(c, p.Text); err != nil {
			return "", err
		}
	} else if choices.LocalSkip && len(p.Local) > 0 {
		skipLocal(c, p.Local)
	}
	c["log"] = map[string]any{"level": "warn", "output": filepath.Join(dir, logName), "timestamp": true}
	object(c, "experimental")["cache_file"] = map[string]any{"enabled": true, "path": filepath.Join(dir, "cache.db"), "store_fakeip": true}
	if outs, ok := c["outbounds"].([]any); ok {
		for _, o := range outs {
			if m, ok := o.(map[string]any); ok && m["type"] == "smart" {
				m["state_file"] = filepath.Join(dir, "paths.json")
				if prefer != "" {
					m["prefer"] = prefer
				}
			}
		}
	}
	b, err := json.Marshal(c)
	return string(b), err
}

// tame keeps the parts that describe how to reach a server, and removes every setting that names a file. On Windows the
// engine has the rights of the system: the link of a stranger must not be able to make it write or read files there.
func tame(c map[string]any) {
	for key := range c {
		switch key {
		case "dns", "inbounds", "outbounds", "route":
			withoutFiles(c[key], key)
		default:
			delete(c, key)
		}
	}
}

func withoutFiles(v any, name string) {
	switch v := v.(type) {
	case []any:
		for _, item := range v {
			withoutFiles(item, name)
		}
	case map[string]any:
		for key, item := range v {
			web := name == "transport" || v["type"] == "https" || v["type"] == "h3" // here "path" is a part of an address
			if fileSetting.MatchString(key) && !harmless[key] || key == "path" && !web {
				delete(v, key)
				continue
			}
			withoutFiles(item, key)
		}
	}
}

var (
	fileSetting = regexp.MustCompile(`_path$|(^|_)(directory|files?|output)$|^external_ui`)
	harmless    = map[string]bool{"process_path": true, "tcp_multi_path": true}
)

// skipLocal sends the given names around the VPN: they get the answers of the phone's own DNS server instead of our
// placeholder addresses, and their connections leave directly.
func skipLocal(c map[string]any, names []string) {
	resolver := object(c, "dns")
	rules, _ := resolver["rules"].([]any)
	resolver["rules"] = append([]any{map[string]any{"domain_suffix": names, "server": "local"}}, rules...)
	route := object(c, "route")
	rules, _ = route["rules"].([]any)
	at := 0
	for i, r := range rules { // behind the rules that find out the name of a connection
		if m, ok := r.(map[string]any); ok && (m["action"] == "sniff" || m["action"] == "hijack-dns") {
			at = i + 1
		}
	}
	out := append([]any{}, rules[:at]...)
	out = append(out, map[string]any{"domain_suffix": names, "outbound": "direct"})
	route["rules"] = append(out, rules[at:]...)
}

func object(c map[string]any, key string) map[string]any {
	m, ok := c[key].(map[string]any)
	if !ok {
		m = map[string]any{}
		c[key] = m
	}
	return m
}
