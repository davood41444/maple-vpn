package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"time"

	"github.com/sagernet/sing-box/maple/core"

	"github.com/tailscale/go-winio"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const serviceName = "MapleVPN"

var ( // tests change them
	// Only administrators and Windows can make a pipe below this name, so nobody can pretend to be the service.
	pipeName = `\\.\pipe\ProtectedPrefix\Administrators\MapleVPN`
	// Whoever sits at the computer may read and write, but not add another end to the pipe. Other computers in the network
	// may not do anything.
	pipeRights = `D:P(D;;GA;;;NU)(A;;GA;;;SY)(A;;GA;;;BA)(A;;0x12019b;;;IU)`
	// The profiles hold the secrets of the users: only Windows and administrators read them.
	dataRights = `D:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)`
	// home is the folder of this program. Users cannot write there.
	home = func() string { self, _ := os.Executable(); return filepath.Dir(self) }
)

func system() string {
	v := windows.RtlGetVersion()
	return fmt.Sprintf("Windows %d.%d.%d", v.MajorVersion, v.MinorVersion, v.BuildNumber)
}

func folder(name string) string { return filepath.Join(home(), name) }

func runService() {
	if err := svc.Run(serviceName, service{}); err != nil {
		os.Exit(1)
	}
}

// comeBack tells Windows to start the service again after a crash. The window waits for it and connects again.
func comeBack(name string) {
	m, err := mgr.Connect()
	if err != nil {
		return
	}
	defer m.Disconnect()
	s, err := m.OpenService(name)
	if err != nil {
		return
	}
	defer s.Close()
	again := func(wait time.Duration) mgr.RecoveryAction {
		return mgr.RecoveryAction{Type: mgr.ServiceRestart, Delay: wait}
	}
	s.SetRecoveryActions([]mgr.RecoveryAction{again(time.Second), again(3 * time.Second), again(15 * time.Second)}, 3600)
}

type service struct{}

func (service) Execute(_ []string, requests <-chan svc.ChangeRequest, state chan<- svc.Status) (bool, uint32) {
	state <- svc.Status{State: svc.StartPending}
	data := folder("Data")
	if err := protect(data); err != nil {
		return true, 1
	}
	keepCrash(filepath.Join(data, "crash.log"))
	door, err := listen(pipeName, pipeRights)
	if err != nil {
		return true, 2
	}
	failed := make(chan error, 1)
	go func() { failed <- serve(door, data, folder("Update")) }()
	state <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	go comeBack(serviceName)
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
				farewell()
				core.Stop()
				return false, 0
			}
		}
	}
}

// keepCrash writes the reason of a crash to a file, because a service has no window that would show it. The last one stays.
func keepCrash(name string) {
	if i, err := os.Stat(name); err == nil && i.Size() > 0 {
		os.Remove(name + ".old")
		os.Rename(name, name+".old")
	}
	if f, err := os.Create(name); err == nil {
		debug.SetCrashOutput(f, debug.CrashOptions{})
		f.Close()
	}
}

// farewell: the service only ends when the app is updated or removed. The window has to go first, its file is replaced.
func farewell() {
	w := shown.Load()
	if w == nil {
		return
	}
	go w.say(map[string]any{"ev": "bye"})
	for range 40 {
		time.Sleep(100 * time.Millisecond)
		if shown.Load() == nil {
			return
		}
	}
}

func listen(name, rights string) (net.Listener, error) {
	return winio.ListenPipe(name, &winio.PipeConfig{SecurityDescriptor: rights, InputBufferSize: 64 << 10, OutputBufferSize: 64 << 10})
}

// serve waits for a window, serves it until it is closed, and waits for the next one. One at a time: there is one VPN for
// the whole computer.
func serve(l net.Listener, data, updates string) error {
	defer l.Close()
	for {
		c, err := l.Accept()
		if err != nil {
			return err
		}
		if user, err := visitor(c); err == nil {
			dir := filepath.Join(data, user)
			if os.MkdirAll(dir, 0o700) == nil {
				talk(c, &window{out: patient{c}, dir: dir, updates: updates})
			}
		}
		c.Close()
	}
}

// patient gives up on a window that does not listen any more, so that it cannot hold up the VPN.
type patient struct{ net.Conn }

func (p patient) Write(b []byte) (int, error) {
	p.SetWriteDeadline(time.Now().Add(5 * time.Second))
	n, err := p.Conn.Write(b)
	if err != nil {
		p.Close()
	}
	return n, err
}

// visitor is the identity of the Windows user at the other end of the pipe. Every user has their own files.
func visitor(c net.Conn) (string, error) {
	h, ok := c.(interface{ Fd() uintptr })
	if !ok {
		return "", errors.New("not a pipe")
	}
	var id uint32
	if err := windows.GetNamedPipeClientProcessId(windows.Handle(h.Fd()), &id); err != nil {
		return "", err
	}
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, id)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(process)
	var token windows.Token
	if err = windows.OpenProcessToken(process, windows.TOKEN_QUERY, &token); err != nil {
		return "", err
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil {
		return "", err
	}
	return user.User.Sid.String(), nil
}

// protect makes the folder of the profiles, for Windows and administrators only.
func protect(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	rights, err := windows.SecurityDescriptorFromString(dataRights)
	if err != nil {
		return err
	}
	list, _, err := rights.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, list, nil)
}

var versionText = regexp.MustCompile(`^[0-9]+(\.[0-9]+){1,3}$`)

// updateFile is the place for the file of a new version. Older files in it are not needed any more.
func updateFile(dir, version string) (string, error) {
	if !versionText.MatchString(version) {
		return "", errors.New("bad version")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	name := filepath.Join(dir, "MapleVPN-"+version+".msi")
	old, _ := filepath.Glob(filepath.Join(dir, "MapleVPN-*.msi*"))
	for _, f := range old {
		if f != name && f != name+".part" {
			os.Remove(f)
		}
	}
	return name, nil
}

// clean: the app is being removed.
func clean() {
	os.RemoveAll(folder("Data"))
	os.RemoveAll(folder("Update"))
}
