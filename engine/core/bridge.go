package core

import (
	"encoding/json"
	"errors"
	"math/rand/v2"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/sagernet/sing-box/protocol/home"

	"github.com/sagernet/sing-box"
)

// A bridge is a computer at somebody's home that helps others to reach our servers, see ../home. It is a program of its
// own and has nothing to do with the VPN, which may run on the same computer.

// bridgeState is what stays on the disk. The key of the bridge is in it.
type bridgeState struct {
	URI    string `json:"uri"`
	Key    string `json:"key"`
	Paused bool   `json:"paused"`
	Speed  int64  `json:"speed"` // megabits per second, 0 = no limit
	Most   int64  `json:"most"`  // gigabytes in a month, 0 = no limit
	Port   int    `json:"port"`  // UDP, chosen once: somebody may have opened it in the router
	Open   bool   `json:"open"`  // the bridge may ask the router to open it
	Awake  bool   `json:"awake"` // the computer does not go to sleep by itself
	Month  string `json:"month"`
	Used   int64  `json:"used"` // bytes in this month over the internet line of the home: everything goes in and out again
}

// BridgeStatus is what the window shows.
type BridgeStatus struct {
	home.Status
	Version string `json:"version"`
	Code    bool   `json:"code"` // there is one
	Paused  bool   `json:"paused"`
	Spent   bool   `json:"spent"` // the gigabytes of this month are used up
	Speed   int64  `json:"speed"`
	Most    int64  `json:"most"`
	Open    bool   `json:"open"`
	Awake   bool   `json:"awake"`
	Used    int64  `json:"used"`
	Problem string `json:"problem,omitempty"`
}

const mostAtFirst = 300

// Bridge runs the bridge of this computer, with its files in dir.
type Bridge struct {
	dir string
	log string // "" = nobody writes anything down

	mu      sync.Mutex
	state   bridgeState
	box     *box.Box
	cancel  func()
	running *home.Bridge
	counted int64
	saved   time.Time
	problem string
	quit    chan struct{}
}

// OpenBridge starts the bridge as soon as it has a code. logLevel is only for tests.
func OpenBridge(dir, logLevel string) (*Bridge, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	b := &Bridge{dir: dir, log: logLevel, state: bridgeState{Most: mostAtFirst}, quit: make(chan struct{})}
	if data, err := os.ReadFile(b.file()); err == nil {
		json.Unmarshal(data, &b.state)
	}
	b.mu.Lock()
	if b.state.Port == 0 {
		b.state.Port = 20_000 + rand.IntN(28_000) // below those that Windows gives to other programs
		b.save()
	}
	b.start()
	b.mu.Unlock()
	go b.watch()
	return b, nil
}

func (b *Bridge) file() string { return filepath.Join(b.dir, "bridge.json") }

func (b *Bridge) save() error {
	data, _ := json.Marshal(b.state)
	b.saved = time.Now()
	if err := os.WriteFile(b.file()+".new", data, 0o600); err != nil {
		return err
	}
	return os.Rename(b.file()+".new", b.file())
}

var bridgeKey = regexp.MustCompile(`^[\w-]{32,64}$`)

// ErrBridgeCode: this is not a code from the panel.
var ErrBridgeCode = errors.New("code")

// SetCode takes the code from the panel, an address with a key behind it.
func (b *Bridge) SetCode(code string) error {
	u, err := url.Parse(strings.TrimSpace(code))
	local := err == nil && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost") // tests
	if err != nil || u.Scheme != "https" && !local || u.Host == "" || u.Path != "/home" || !bridgeKey.MatchString(u.Fragment) {
		return ErrBridgeCode
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.state.URI, b.state.Key, b.state.Paused = u.Scheme+"://"+u.Host+"/home/bridge", u.Fragment, false
	b.start()
	return b.save()
}

// Forget ends the bridge: the code is gone, the rest stays.
func (b *Bridge) Forget() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.state.URI, b.state.Key = "", ""
	b.start()
	return b.save()
}

// Set changes the wishes of the people at this computer.
func (b *Bridge) Set(paused, awake, open bool, speed, most int64) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.state.Paused, b.state.Awake, b.state.Open, b.state.Speed, b.state.Most = paused, awake, open, max(0, min(speed, 10_000)), max(0, min(most, 100_000))
	b.limit()
	return b.save()
}

func (b *Bridge) spent() bool { return b.state.Most > 0 && b.state.Used >= b.state.Most*1e9 }

func (b *Bridge) limits() home.Limits {
	return home.Limits{Speed: b.state.Speed * 1e6 / 8, Full: b.state.Paused || b.spent(), Open: b.state.Open}
}

func (b *Bridge) limit() {
	if b.running != nil {
		b.running.SetLimits(b.limits())
	}
}

// start puts the bridge into the state that b.state wants.
func (b *Bridge) start() {
	b.count()
	if b.box != nil {
		b.cancel()
		b.box.Close()
		b.box, b.running, b.counted = nil, nil, 0
	}
	b.problem = ""
	if b.state.Key == "" {
		return
	}
	in := map[string]any{"type": home.Type, "tag": "home", "uri": b.state.URI, "key": b.state.Key, "version": Version, "port": b.state.Port, "speed": b.limits().Speed, "full": b.limits().Full, "open": b.limits().Open}
	log := map[string]any{"disabled": true}
	if b.log != "" {
		log = map[string]any{"level": b.log, "timestamp": true}
	}
	// The sockets belong to the real network of the computer, also while a VPN is on. Names do not go through the VPN either.
	config, _ := json.Marshal(map[string]any{"log": log, "inbounds": []any{in}, "outbounds": []any{map[string]any{"type": "direct", "tag": "direct"}},
		"dns":   map[string]any{"servers": []any{map[string]any{"type": "https", "tag": "dns", "server": "1.1.1.1"}}, "strategy": "ipv4_only"},
		"route": map[string]any{"auto_detect_interface": true, "default_domain_resolver": "dns"}})
	instance, _, cancel, err := launch(b.dir, string(config), nil)
	if err != nil {
		b.problem = err.Error()
		return
	}
	b.box, b.cancel, b.running, b.counted = instance, cancel, home.Current(), 0
}

// count adds what has gone through since the last time.
func (b *Bridge) count() {
	if month := time.Now().Format("2006-01"); month != b.state.Month {
		b.state.Month, b.state.Used = month, 0
	}
	if b.running == nil {
		return
	}
	s := b.running.Status()
	all := (s.Up + s.Down) * 2
	b.state.Used += all - b.counted
	b.counted = all
}

func (b *Bridge) watch() {
	full := false
	for {
		select {
		case <-b.quit:
			return
		case <-time.After(2 * time.Second):
		}
		b.mu.Lock()
		used := b.state.Used
		b.count()
		if b.spent() != full {
			full = !full
			b.limit()
		}
		if b.state.Used != used && time.Since(b.saved) > time.Minute {
			b.save()
		}
		if b.box == nil && b.state.Key != "" && time.Since(b.saved) > 20*time.Second { // there was no network, for example
			b.saved = time.Now()
			b.start()
		}
		b.mu.Unlock()
	}
}

// Status is asked every second by the window.
func (b *Bridge) Status() BridgeStatus {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.count()
	s := BridgeStatus{Version: Version, Code: b.state.Key != "", Paused: b.state.Paused, Spent: b.spent(), Speed: b.state.Speed, Most: b.state.Most, Open: b.state.Open, Awake: b.state.Awake, Used: b.state.Used, Problem: b.problem}
	if b.running != nil {
		s.Status = b.running.Status()
	}
	return s
}

// Busy: the computer should not go to sleep now.
func (b *Bridge) Busy() bool {
	s := b.Status()
	return s.Phones > 0 || s.Awake && s.Code && !s.Paused && !s.Spent
}

func (b *Bridge) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	select {
	case <-b.quit:
		return
	default:
		close(b.quit)
	}
	b.count()
	b.save()
	if b.box != nil {
		b.cancel()
		b.box.Close()
		b.box, b.running = nil, nil
	}
}
