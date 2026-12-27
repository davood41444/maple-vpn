package core

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/sagernet/sing-box/protocol/smart"
)

// The panel shows which devices of a person are connected. The app tells it: when a path works, now and then while the
// VPN is in use, and when the user disconnects. A quiet phone says nothing. Our own panel only, never somebody else's server.
const hereEvery = 90 * time.Second

var (
	hereLook = 5 * time.Second // both are shorter in tests
	hereGap  = 15 * time.Second
	engineIs = func() (now smart.Status, idle bool) {
		if s := smart.Current(); s != nil {
			return s.Status(false), s.Idle()
		}
		return
	}
	post = func(ctx context.Context, hints map[string][]string, direct bool, address string, body []byte) error {
		c := newClient(hints, direct)
		defer c.http.CloseIdleConnections()
		_, err := c.do(ctx, "POST", address, body, 4<<10)
		return err
	}
	hereLock sync.Mutex
	hereStop context.CancelFunc
	hereBye  func()
	deviceID = regexp.MustCompile(`^[0-9a-f]{16}$`)
)

// device is a random number that tells the devices of one person apart.
func device(dir string) string {
	name := filepath.Join(dir, "device")
	if b, err := os.ReadFile(name); err == nil && deviceID.Match(b) {
		return string(b)
	}
	b := make([]byte, 8)
	rand.Read(b)
	id := hex.EncodeToString(b)
	writeFile(name, []byte(id))
	return id
}

// Here starts to tell the panel of the subscription that this device is connected.
func Here(dir, base string) {
	hereLock.Lock()
	defer hereLock.Unlock()
	if hereStop != nil {
		hereStop()
	}
	hereStop, hereBye = nil, nil
	if base == "" || isForeign(base) {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	told := make(chan struct{}) // closed when the panel has heard of the connection
	id := device(dir)
	hereStop = cancel
	hereBye = func() {
		select {
		case <-told:
			ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
			hereStop = cancel // a new start ends it
			go func() {
				defer cancel()
				for ctx.Err() == nil {
					if err := tell(ctx, dir, base, id, false, nil, true); err == nil || refused(err) {
						return
					}
					select {
					case <-ctx.Done():
					case <-time.After(4 * time.Second):
					}
				}
			}()
		default:
		}
	}
	go here(ctx, dir, base, id, told)
}

// Gone tells it that the user has disconnected. Called when the VPN has ended, so this goes over the plain internet.
func Gone() {
	hereLock.Lock()
	defer hereLock.Unlock()
	if hereStop != nil {
		hereStop()
	}
	bye := hereBye
	hereStop, hereBye = nil, nil
	if bye != nil {
		bye()
	}
}

func here(ctx context.Context, dir, base, id string, told chan struct{}) {
	ticker := time.NewTicker(hereLook)
	defer ticker.Stop()
	first, path, at := true, "", time.Time{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		now, idle := engineIs()
		since := time.Since(at)
		if now.State != "on" || since < hereGap || !first && (idle || since < hereEvery && now.Path == path) {
			continue
		}
		at = time.Now()
		err := tell(ctx, dir, base, id, true, &now, false)
		if refused(err) {
			return // an older panel, or the subscription has ended
		}
		if err == nil {
			path = now.Path
			if first {
				first = false
				close(told)
				ticker.Reset(3 * hereLook) // from now on only changes matter
			}
		}
	}
}

func refused(err error) bool {
	var status statusError
	return errors.As(err, &status) && (status == http.StatusNotFound || status == http.StatusForbidden)
}

func tell(ctx context.Context, dir, base, id string, on bool, s *smart.Status, direct bool) error {
	message := map[string]any{"id": id, "on": on, "n": time.Now().UnixMilli()} // n: a late message must not undo a newer one
	if s != nil {
		message["path"], message["site"] = s.Path, s.Site
		message["pinned"] = strings.HasPrefix(s.Prefer, smart.Pin)
	}
	body, _ := json.Marshal(message)
	var hints map[string][]string
	if p, _ := LoadProfile(dir); p != nil {
		hints = p.Hosts
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return post(ctx, hints, direct, base+"/here", body)
}
