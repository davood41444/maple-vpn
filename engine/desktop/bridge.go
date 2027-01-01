package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"time"
	"unsafe"

	"github.com/sagernet/sing-box/maple/core"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
)

// The bridge is a service too, but one with hardly any rights: it only needs the network. Its window comes in over a pipe
// and may come and go, the bridge stays.

const bridgeService = "MapleBridge"

var bridgePipe = `\\.\pipe\ProtectedPrefix\LocalService\MapleBridge`

// bridgePipeRights: as for the VPN, and the service itself, which is no administrator.
const bridgePipeRights = `D:P(D;;GA;;;NU)(A;;GA;;;SY)(A;;GA;;;BA)(A;;GA;;;LS)(A;;0x12019b;;;IU)`

// bridgeFolder is the place where Windows keeps the files of such services. Ordinary users cannot read it.
func bridgeFolder() string {
	root, err := windows.GetSystemWindowsDirectory()
	if err != nil {
		root = `C:\Windows`
	}
	return filepath.Join(root, "ServiceProfiles", "LocalService", "AppData", "Local", "MapleBridge")
}

// setupBridge does what only an administrator may: the service comes back after a crash, and the firewall of Windows lets
// UDP packets through to this program and no other. (A rule for the service by its name never fits: a service only has an
// identity of its own, a SID, when it asks for one.)
func setupBridge() {
	comeBack(bridgeService)
	firewall(false)
	firewall(true)
}

func cleanBridge() {
	firewall(false)
	os.RemoveAll(bridgeFolder())
}

func firewall(open bool) {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return
	}
	program, err := os.Executable()
	if err != nil {
		return
	}
	order := []string{"advfirewall", "firewall", "delete", "rule", "name=Maple Bridge"}
	if open {
		order = []string{"advfirewall", "firewall", "add", "rule", "name=Maple Bridge", "dir=in", "action=allow", "protocol=UDP", "program=" + program, "profile=any",
			"description=Phones in strict mobile networks reach the bridge."}
	}
	exec.Command(filepath.Join(system, "netsh.exe"), order...).Run()
}

type bridge struct{}

func runBridge() {
	if err := svc.Run(bridgeService, bridge{}); err != nil {
		os.Exit(1)
	}
}

func (bridge) Execute(_ []string, requests <-chan svc.ChangeRequest, state chan<- svc.Status) (bool, uint32) {
	state <- svc.Status{State: svc.StartPending}
	dir := bridgeFolder()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return true, 1
	}
	keepCrash(filepath.Join(dir, "crash.log"))
	door, err := listen(bridgePipe, bridgePipeRights)
	if err != nil {
		return true, 2
	}
	b, err := core.OpenBridge(dir, "")
	if err != nil {
		return true, 3
	}
	failed := make(chan error, 1)
	go func() { failed <- serveBridge(door, b) }()
	go stayAwake(b)
	state <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		select {
		case err := <-failed:
			panic(err) // Windows starts it again
		case r := <-requests:
			switch r.Cmd {
			case svc.Interrogate:
				state <- r.CurrentStatus
			case svc.Stop, svc.Shutdown:
				state <- svc.Status{State: svc.StopPending, WaitHint: 10_000}
				door.Close()
				b.Close()
				return false, 0
			}
		}
	}
}

// tryBridge is the same in a console, for tests.
func tryBridge(pipe, dir, log string) {
	door, err := listen(pipe, bridgePipeRights+"(A;;GA;;;OW)")
	if err == nil {
		var b *core.Bridge
		if b, err = core.OpenBridge(dir, log); err == nil {
			go stayAwake(b)
			end := make(chan os.Signal, 1)
			signal.Notify(end, os.Interrupt)
			go func() { <-end; b.Close(); os.Exit(0) }()
			err = serveBridge(door, b)
		}
	}
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

func serveBridge(l net.Listener, b *core.Bridge) error {
	for {
		c, err := l.Accept()
		if err != nil {
			return err
		}
		go talkBridge(patient{c}, b)
	}
}

// talkBridge tells a window every second how things are, and does what it says.
func talkBridge(c net.Conn, b *core.Bridge) {
	defer c.Close()
	w := &window{out: c}
	tell := func() { w.say(map[string]any{"ev": "bridge", "status": b.Status()}) }
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			tell()
			select {
			case <-done:
				return
			case <-time.After(time.Second):
			}
		}
	}()
	lines := bufio.NewScanner(c)
	for lines.Scan() {
		var c struct {
			Cmd    string `json:"cmd"`
			Code   string `json:"code"`
			Paused bool   `json:"paused"`
			Awake  bool   `json:"awake"`
			Open   bool   `json:"open"`
			Speed  int64  `json:"speed"`
			Most   int64  `json:"most"`
		}
		if json.Unmarshal(lines.Bytes(), &c) != nil {
			continue
		}
		var err error
		switch c.Cmd {
		case "code":
			err = b.SetCode(c.Code)
		case "forget":
			err = b.Forget()
		case "set":
			err = b.Set(c.Paused, c.Awake, c.Open, c.Speed, c.Most)
		}
		if err != nil {
			w.fail(c.Cmd, err)
		} else {
			w.say(map[string]any{"ev": c.Cmd, "ok": true})
		}
		tell()
	}
}

// stayAwake keeps the computer from going to sleep by itself while somebody is connected, or always if its people want that.
func stayAwake(b *core.Bridge) {
	kernel := windows.NewLazySystemDLL("kernel32.dll")
	why, _ := windows.UTF16PtrFromString("Maple Bridge is in use")
	reason := struct {
		version, flags uint32
		text           *uint16
		_              [3]uintptr // the other form of a reason is longer
	}{0, 1, why, [3]uintptr{}}
	h, _, _ := kernel.NewProc("PowerCreateRequest").Call(uintptr(unsafe.Pointer(&reason)))
	if h == 0 || h == uintptr(windows.InvalidHandle) {
		return
	}
	const system = 1
	on := false
	for range time.Tick(5 * time.Second) {
		if busy := b.Busy(); busy != on {
			name := "PowerClearRequest"
			if busy {
				name = "PowerSetRequest"
			}
			if r, _, _ := kernel.NewProc(name).Call(h, system); r != 0 {
				on = busy
			}
		}
	}
}
