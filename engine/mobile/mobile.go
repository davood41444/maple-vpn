// Package mobile is the engine as the Android app sees it. gomobile turns it into a Java library, so only simple types
// cross the border; lists are separated by spaces and records are JSON.
package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/common/certificate"
	"github.com/sagernet/sing-box/maple/core"
	"github.com/sagernet/sing/service"
)

// Platform is implemented by the VPN service.
type Platform interface {
	// Protect keeps a socket of the engine out of the VPN.
	Protect(fd int32) bool
	// OpenTun creates the VPN interface and returns its file descriptor, or -1.
	OpenTun(mtu int32, addresses string, routes string, dns string) int32
	// Networks lists the phone's networks as JSON, see network in platform.go.
	Networks() string
	// WatchNetwork starts (or with nil ends) reports about the current network.
	WatchNetwork(watcher *NetworkWatcher)
	// Changed is called when the active path or its state changed.
	Changed()
}

var (
	access  sync.Mutex
	dir     string
	pending *core.Update
)

// onGo runs f on a goroutine of its own: calls from Java arrive on a thread whose stack Go must not grow (go#68760).
func onGo(f func()) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		f()
	}()
	<-done
}

// Setup must be called first. path is a private folder of the app.
func Setup(path, system string) {
	onGo(func() {
		access.Lock()
		defer access.Unlock()
		dir = path
		core.Platform, core.System = "android", system
		os.MkdirAll(filepath.Join(path, "tmp"), 0o700)
	})
}

// Prepare gets what takes long ready before the user connects.
func Prepare() { onGo(certificate.Prepare) }

func Version() string { return core.Version }

// ParseLink returns the clean link or fails.
func ParseLink(text string) (link string, err error) { return core.ParseLink(text) }

// Scan returns the link in the QR code of a grey picture, one byte per pixel. The error is "no code" or "bad link".
// The pictures of a running camera are not looked at thoroughly.
func Scan(pix []byte, width, height, stride int32, thorough bool) (link string, err error) {
	onGo(func() { link, err = core.Scan(pix, int(width), int(height), int(stride), thorough) })
	return
}

// Fetch gets the profile. The result is JSON: {"changed":bool,"profile":{...}}. The error is a short code.
func Fetch(link string, direct bool) (result string, err error) {
	onGo(func() {
		var p *core.Profile
		var changed bool
		if p, changed, err = core.Fetch(dir, link, direct); err != nil {
			return
		}
		b, _ := json.Marshal(map[string]any{"changed": changed, "profile": p.Public()})
		result = string(b)
	})
	return
}

// Profile returns the stored profile as JSON, or "".
func Profile() (result string) {
	onGo(func() {
		if p, err := core.LoadProfile(dir); err == nil {
			b, _ := json.Marshal(p.Public())
			result = string(b)
		}
	})
	return
}

// Open makes another server the one that is used and returns its profile as JSON. cached: what is stored of it will do.
func Open(link string, cached bool) (result string, err error) {
	onGo(func() {
		var p *core.Profile
		if p, err = core.Open(dir, link, cached); err != nil {
			return
		}
		b, _ := json.Marshal(p.Public())
		result = string(b)
	})
	return
}

// Forget removes what is stored of a server.
func Forget(link string) { onGo(func() { core.Forget(dir, link) }) }

// Start connects with the stored profile, which is the one of link. text: the emergency mode.
func Start(platform Platform, link, prefer string, localSkip, text bool) (err error) {
	onGo(func() {
		var config string
		if config, err = core.BuildConfig(dir, core.Choices{Prefer: prefer, LocalSkip: localSkip, Text: text}); err != nil {
			return
		}
		core.Protect = func(fd uintptr) error {
			if !platform.Protect(int32(fd)) {
				return errors.New("protect failed")
			}
			return nil
		}
		err = core.Start(dir, config, func(ctx context.Context) context.Context {
			return service.ContextWith[adapter.PlatformInterface](ctx, &platformInterface{app: platform})
		})
		if err != nil {
			core.Protect = nil
			return
		}
		core.OnChange(platform.Changed)
		core.Here(dir, link)
	})
	return
}

func Stop() {
	onGo(func() {
		core.OnChange(nil)
		core.Stop()
		core.Protect = nil
		core.Gone()
	})
}

func Running() bool { return core.Running() }

// Started is the unix time of the start, 0 when off.
func Started() int64 { return core.Started() }

func Status(events bool) (s string) {
	onGo(func() { s = core.Status(events) })
	return
}

// Test measures the paths of a server while the VPN is off, and returns when it is done. TestStatus tells the results so
// far, in the form of Status. speed: also how fast they are, else only whether they answer.
func Test(platform Platform, link string, speed bool) (err error) {
	onGo(func() {
		err = core.Test(dir, link, speed, func(ctx context.Context) context.Context {
			return service.ContextWith[adapter.PlatformInterface](ctx, &platformInterface{app: platform})
		}, nil)
	})
	return
}

func TestStatus() string { return core.TestStatus() }
func StopTest()          { onGo(core.StopTest) }

func Prefer(v string) { onGo(func() { core.Prefer(v) }) }
func Recheck()        { onGo(core.Recheck) }
func Sleep()          { onGo(core.Sleep) }
func Wake()           { onGo(core.Wake) }

func Report(link, device, note string) (err error) {
	onGo(func() { err = core.Report(dir, link, device, note) })
	return
}

// CheckUpdate returns JSON {"version","notes","size"} when there is a newer version for this kind of phone, else "".
func CheckUpdate(abi string) (result string, err error) {
	onGo(func() {
		var u *core.Update
		if u, err = core.CheckUpdate(dir, "android-"+abi); err != nil || u == nil {
			return
		}
		access.Lock()
		pending = u
		access.Unlock()
		b, _ := json.Marshal(map[string]any{"version": u.Version, "notes": u.Notes, "size": u.Files["android-"+abi].Size})
		result = string(b)
	})
	return
}

// DownloadUpdate stores the update that CheckUpdate found at path.
func DownloadUpdate(abi, path string) (err error) {
	onGo(func() {
		access.Lock()
		u := pending
		access.Unlock()
		if u == nil {
			err = errors.New("nothing to download")
			return
		}
		err = u.Download("android-"+abi, path)
	})
	return
}

func UpdateProgress() int32 { return core.Progress.Load() }
