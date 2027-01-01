// The engine of the Windows app. The window tells it what to do, and it answers, with one JSON object per line.
//
//	maple-engine service             a Windows service, set up by the installer; the window comes in over a pipe
//	maple-engine clean               removes what the service has stored, when the app is uninstalled
//	maple-engine pipe <name> <dir>   the same as the service, but in a console: for tests
//	maple-engine bridge              the service of Maple Bridge, a program of its own (bridge.go)
//	maple-engine bridge-setup        the installer calls it: this service may not change its own settings
//	maple-engine bridge-clean        removes what that one has stored
//	maple-engine bridge-pipe <name> <dir> [log level]
//	maple-engine                     over standard input and output, with the rights of the window: for tests
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sagernet/sing-box/maple/core"
)

type command struct {
	Cmd    string `json:"cmd"`
	Dir    string `json:"dir"` // only in tests, the service has its own folder
	Link   string `json:"link"`
	Prefer string `json:"prefer"`
	Note   string `json:"note"`
	Device string `json:"device"`
	Direct bool   `json:"direct"`
	Cached bool   `json:"cached"` // "open": what is stored of the server will do
	Local  bool   `json:"local"`  // Iranian sites around the VPN
	Text   bool   `json:"text"`   // "start": the emergency mode
	Speed  bool   `json:"speed"`  // "test": not only whether the paths answer
	Tag    string `json:"tag"`    // comes back with the answer to "fetch" and "scan"
	Pixels []byte `json:"pixels"` // a grey picture
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// window is the program at the other end.
type window struct {
	out     io.Writer
	lock    sync.Mutex
	dir     string // the files of this user; "" = the command says where
	updates string // where a new version is stored; "" = beside the files of the user
	pending *core.Update
}

var shown atomic.Pointer[window] // the one that hears about the connection

func main() {
	core.Platform = "windows"
	core.System = system()
	core.OnChange(status)
	arg := func(i int) string {
		if i < len(os.Args) {
			return os.Args[i]
		}
		return ""
	}
	switch arg(1) {
	case "version":
		fmt.Println(core.Version, core.Code)
	case "service":
		runService()
	case "clean":
		clean()
	case "bridge":
		runBridge()
	case "bridge-setup":
		setupBridge()
	case "bridge-clean":
		cleanBridge()
	case "bridge-pipe":
		tryBridge(arg(2), arg(3), arg(4))
	case "pipe":
		door, err := listen(arg(2), pipeRights+"(A;;GA;;;OW)")
		if err == nil {
			err = serve(door, arg(3), arg(3))
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	default:
		talk(os.Stdin, &window{out: os.Stdout})
	}
}

// talk serves one window until it is closed. The VPN ends with it, however that happens.
func talk(from io.Reader, w *window) {
	shown.Store(w)
	defer core.Gone()
	defer core.Stop()
	defer shown.Store(nil)
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case <-done:
				return
			case <-time.After(time.Second):
				status()
			}
		}
	}()
	lines := bufio.NewScanner(from)
	lines.Buffer(make([]byte, 64<<10), 32<<20) // a picture is one line
	for lines.Scan() {
		var c command
		if json.Unmarshal(lines.Bytes(), &c) != nil {
			continue
		}
		if w.dir != "" {
			c.Dir = w.dir
		}
		switch c.Cmd {
		case "start", "stop", "prefer", "recheck", "forget", "stoptest": // in order
			w.handle(c)
		default:
			go w.handle(c)
		}
	}
}

func (w *window) say(v any) {
	b, _ := json.Marshal(v)
	w.lock.Lock()
	defer w.lock.Unlock()
	w.out.Write(append(b, '\n'))
}

func (w *window) fail(ev string, err error) {
	w.say(map[string]any{"ev": ev, "ok": false, "error": err.Error()})
}

func status() {
	if w := shown.Load(); w != nil && core.Running() {
		w.say(map[string]any{"ev": "status", "started": core.Started(), "status": json.RawMessage(core.Status(false))})
	}
}

func (w *window) handle(c command) {
	switch c.Cmd {
	case "start":
		if core.Running() { // the window may ask twice; new settings come after a "stop"
			w.say(map[string]any{"ev": "started", "ok": true})
			return
		}
		config, err := core.BuildConfig(c.Dir, core.Choices{Prefer: c.Prefer, LocalSkip: c.Local, Text: c.Text})
		if err == nil {
			err = core.Start(c.Dir, config, nil)
		}
		if err != nil {
			w.fail("started", err)
			return
		}
		core.Here(c.Dir, c.Link)
		w.say(map[string]any{"ev": "started", "ok": true})
	case "stop":
		core.Stop()
		core.Gone()
		w.say(map[string]any{"ev": "stopped"})
	case "test": // the paths of a server while the VPN is off; the answers come one by one, "done" is the last
		tell := func(done bool, err error) {
			answer := map[string]any{"ev": "test", "ok": err == nil, "done": done, "link": c.Link}
			if err != nil {
				answer["error"] = err.Error()
			} else {
				answer["status"] = json.RawMessage(core.TestStatus())
			}
			w.say(answer)
		}
		tell(true, core.Test(c.Dir, c.Link, c.Speed, nil, func() { tell(false, nil) }))
	case "stoptest":
		core.StopTest()
	case "prefer":
		core.Prefer(c.Prefer)
	case "recheck":
		core.Recheck()
	case "details":
		w.say(map[string]any{"ev": "details", "status": json.RawMessage(core.Status(true))})
	case "link":
		base, err := core.ParseLink(c.Link)
		if err != nil {
			w.fail("link", err)
			return
		}
		w.say(map[string]any{"ev": "link", "ok": true, "link": base})
	case "scan": // the tag "camera" means that more pictures follow
		link, err := core.Scan(c.Pixels, c.Width, c.Height, c.Width, c.Tag != "camera")
		if err != nil {
			w.say(map[string]any{"ev": "scan", "ok": false, "error": err.Error(), "tag": c.Tag})
			return
		}
		w.say(map[string]any{"ev": "scan", "ok": true, "link": link, "tag": c.Tag})
	case "fetch":
		p, changed, err := core.Fetch(c.Dir, c.Link, c.Direct)
		if err != nil {
			w.say(map[string]any{"ev": "profile", "ok": false, "error": err.Error(), "tag": c.Tag, "link": c.Link})
			return
		}
		w.say(map[string]any{"ev": "profile", "ok": true, "changed": changed, "profile": p.Public(), "tag": c.Tag, "link": c.Link})
	case "open": // another server
		p, err := core.Open(c.Dir, c.Link, c.Cached)
		if err != nil {
			w.say(map[string]any{"ev": "opened", "ok": false, "error": err.Error(), "link": c.Link})
			return
		}
		w.say(map[string]any{"ev": "opened", "ok": true, "profile": p.Public(), "link": c.Link})
	case "forget":
		core.Forget(c.Dir, c.Link)
	case "profile": // the stored one
		p, err := core.LoadProfile(c.Dir)
		if err != nil {
			w.fail("stored", err)
			return
		}
		w.say(map[string]any{"ev": "stored", "ok": true, "profile": p.Public()})
	case "report":
		if err := core.Report(c.Dir, c.Link, c.Device, c.Note); err != nil {
			w.fail("reported", err)
			return
		}
		w.say(map[string]any{"ev": "reported", "ok": true})
	case "check":
		u, err := core.CheckUpdate(c.Dir, installer)
		if err != nil {
			w.fail("update", err)
			return
		}
		w.pending = u
		if u == nil {
			w.say(map[string]any{"ev": "update", "ok": true})
			return
		}
		w.say(map[string]any{"ev": "update", "ok": true, "version": u.Version, "notes": u.Notes, "size": u.Files[installer].Size})
	case "download":
		w.download(c.Dir)
	}
}

// installer is the name of our file in the list of a release.
const installer = "windows-msi"

// download stores the new version where only Windows itself and administrators can change it: the window starts the file
// from there. Its content is checked against our signed list.
func (w *window) download(dir string) {
	if w.pending == nil {
		return
	}
	if w.updates != "" {
		dir = w.updates
	}
	path, err := updateFile(dir, w.pending.Version)
	if err != nil {
		w.fail("downloaded", err)
		return
	}
	done := make(chan error, 1)
	go func() { done <- w.pending.Download(installer, path) }()
	for {
		select {
		case err := <-done:
			if err != nil {
				w.fail("downloaded", err)
			} else {
				w.say(map[string]any{"ev": "downloaded", "ok": true, "path": path})
			}
			return
		case <-time.After(400 * time.Millisecond):
			w.say(map[string]any{"ev": "progress", "percent": strconv.Itoa(int(core.Progress.Load()))})
		}
	}
}
