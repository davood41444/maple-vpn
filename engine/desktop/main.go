// The engine of the Windows app. The window talks to it over standard input and output, one JSON object per line.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/sagernet/sing-box/maple/core"
)

var output sync.Mutex

func say(v any) {
	b, _ := json.Marshal(v)
	output.Lock()
	defer output.Unlock()
	os.Stdout.Write(append(b, '\n'))
}

type command struct {
	Cmd    string `json:"cmd"`
	Dir    string `json:"dir"`
	Link   string `json:"link"`
	Prefer string `json:"prefer"`
	Note   string `json:"note"`
	Device string `json:"device"`
	Path   string `json:"path"`
	Direct bool   `json:"direct"`
	Local  bool   `json:"local"`  // Iranian sites around the VPN
	Tag    string `json:"tag"`    // comes back with the answer to "fetch" and "scan"
	Pixels []byte `json:"pixels"` // a grey picture
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

const file = "windows-x64"

var pending *core.Update

func main() {
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println(core.Version, core.Code)
		return
	}
	core.Platform = "windows"
	if len(os.Args) > 1 {
		core.System = os.Args[1]
	}
	core.OnChange(status)
	go func() {
		for range time.Tick(time.Second) {
			status()
		}
	}()
	lines := bufio.NewScanner(os.Stdin)
	lines.Buffer(make([]byte, 64<<10), 32<<20) // a picture is one line
	for lines.Scan() {
		var c command
		if json.Unmarshal(lines.Bytes(), &c) != nil {
			continue
		}
		switch c.Cmd {
		case "start", "stop", "prefer", "recheck": // in order
			handle(c)
		default:
			go handle(c)
		}
	}
	core.Stop() // the window is gone
}

func status() {
	if core.Running() {
		say(map[string]any{"ev": "status", "started": core.Started(), "status": json.RawMessage(core.Status(false))})
	}
}

func fail(ev string, err error) { say(map[string]any{"ev": ev, "ok": false, "error": err.Error()}) }

func handle(c command) {
	switch c.Cmd {
	case "start":
		if core.Running() { // the window may ask twice; new settings come after a "stop"
			say(map[string]any{"ev": "started", "ok": true})
			return
		}
		config, err := core.BuildConfig(c.Dir, core.Choices{Prefer: c.Prefer, LocalSkip: c.Local})
		if err == nil {
			err = core.Start(c.Dir, config, nil)
		}
		if err != nil {
			fail("started", err)
			return
		}
		say(map[string]any{"ev": "started", "ok": true})
	case "stop":
		core.Stop()
		say(map[string]any{"ev": "stopped"})
	case "prefer":
		core.Prefer(c.Prefer)
	case "recheck":
		core.Recheck()
	case "details":
		say(map[string]any{"ev": "details", "status": json.RawMessage(core.Status(true))})
	case "link":
		base, err := core.ParseLink(c.Link)
		if err != nil {
			fail("link", err)
			return
		}
		say(map[string]any{"ev": "link", "ok": true, "link": base})
	case "scan": // the tag "camera" means that more pictures follow
		link, err := core.Scan(c.Pixels, c.Width, c.Height, c.Width, c.Tag != "camera")
		if err != nil {
			say(map[string]any{"ev": "scan", "ok": false, "error": err.Error(), "tag": c.Tag})
			return
		}
		say(map[string]any{"ev": "scan", "ok": true, "link": link, "tag": c.Tag})
	case "fetch":
		p, changed, err := core.Fetch(c.Dir, c.Link, c.Direct)
		if err != nil {
			say(map[string]any{"ev": "profile", "ok": false, "error": err.Error(), "tag": c.Tag})
			return
		}
		p.Config = nil
		say(map[string]any{"ev": "profile", "ok": true, "changed": changed, "profile": p, "tag": c.Tag})
	case "profile": // the stored one
		p, err := core.LoadProfile(c.Dir)
		if err != nil {
			fail("stored", err)
			return
		}
		p.Config = nil
		say(map[string]any{"ev": "stored", "ok": true, "profile": p})
	case "report":
		if err := core.Report(c.Dir, c.Link, c.Device, c.Note); err != nil {
			fail("reported", err)
			return
		}
		say(map[string]any{"ev": "reported", "ok": true})
	case "check":
		u, err := core.CheckUpdate(c.Dir, file)
		if err != nil {
			fail("update", err)
			return
		}
		pending = u
		if u == nil {
			say(map[string]any{"ev": "update", "ok": true})
			return
		}
		say(map[string]any{"ev": "update", "ok": true, "version": u.Version, "notes": u.Notes, "size": u.Files[file].Size})
	case "download":
		if pending == nil {
			return
		}
		done := make(chan error, 1)
		go func() { done <- pending.Download(file, c.Path) }()
		for {
			select {
			case err := <-done:
				if err != nil {
					fail("downloaded", err)
				} else {
					say(map[string]any{"ev": "downloaded", "ok": true, "path": c.Path})
				}
				return
			case <-time.After(400 * time.Millisecond):
				say(map[string]any{"ev": "progress", "percent": strconv.Itoa(int(core.Progress.Load()))})
			}
		}
	}
}
