package main

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/tailscale/go-winio"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
)

// ask sends a command and returns the first answer with this name.
func ask(t *testing.T, c net.Conn, lines *bufio.Scanner, command, answer string) map[string]any {
	t.Helper()
	if command != "" {
		if _, err := c.Write([]byte(command + "\n")); err != nil {
			t.Fatal(err)
		}
	}
	for lines.Scan() {
		var o map[string]any
		if err := json.Unmarshal(lines.Bytes(), &o); err != nil {
			t.Fatal(err)
		}
		if o["ev"] == answer {
			return o
		}
	}
	t.Fatalf("no answer to %s", command)
	return nil
}

// The whole life of the service, as Windows drives it. Only the names and rights differ: this test is not Windows.
func TestService(t *testing.T) {
	me, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	sid, dir := me.User.Sid.String(), t.TempDir()
	home = func() string { return dir }
	pipeName = `\\.\pipe\MapleVPN-test-` + filepath.Base(filepath.Dir(dir))
	pipeRights += "(A;;GA;;;OW)"
	dataRights += "(A;OICI;FA;;;" + sid + ")"
	os.MkdirAll(filepath.Join(dir, "Data"), 0o700)
	os.WriteFile(filepath.Join(dir, "Data", "crash.log"), []byte("the last crash"), 0o600)
	t.Cleanup(func() { debug.SetCrashOutput(nil, debug.CrashOptions{}) }) // it keeps the file open

	requests, state, ended := make(chan svc.ChangeRequest), make(chan svc.Status, 9), make(chan uint32, 1)
	go func() { _, code := service{}.Execute(nil, requests, state); ended <- code }()
	for _, want := range []svc.State{svc.StartPending, svc.Running} {
		if s := <-state; s.State != want {
			t.Fatalf("state %d, not %d", s.State, want)
		}
	}
	dial := func(wait time.Duration) (net.Conn, error) {
		ctx, cancel := context.WithTimeout(context.Background(), wait)
		defer cancel()
		return winio.DialPipeContext(ctx, pipeName)
	}
	c, err := dial(5 * time.Second)
	if err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(c)
	if o := ask(t, c, lines, `{"cmd":"link","link":"hello https://vpn.example/s/abcdefgh1234 !"}`, "link"); o["link"] != "https://vpn.example/s/abcdefgh1234" {
		t.Fatalf("link: %v", o)
	}
	// the window cannot choose a folder
	if o := ask(t, c, lines, `{"cmd":"profile","dir":"C:/Windows"}`, "stored"); o["ok"] != false || !strings.Contains(o["error"].(string), sid) {
		t.Fatalf("stored: %v", o)
	}
	if other, err := dial(300 * time.Millisecond); err == nil {
		other.Close()
		t.Fatal("a second window got in")
	}
	c.Close() // the next window comes when the first one is gone
	if c, err = dial(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	lines = bufio.NewScanner(c)
	ask(t, c, lines, `{"cmd":"details"}`, "details")

	rights, err := windows.GetNamedSecurityInfo(filepath.Join(dir, "Data"), windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil || strings.Count(rights.String(), "(A;") != 3 || !strings.HasPrefix(rights.String(), "D:P") {
		t.Errorf("rights of the data: %v %v", rights, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "Data", "crash.log.old")); string(b) != "the last crash" {
		t.Error("the last crash is gone")
	}

	requests <- svc.ChangeRequest{Cmd: svc.Interrogate, CurrentStatus: svc.Status{State: svc.Running}}
	if s := <-state; s.State != svc.Running {
		t.Fatalf("interrogate: %v", s)
	}
	begin := time.Now()
	requests <- svc.ChangeRequest{Cmd: svc.Stop}
	ask(t, c, lines, "", "bye")
	c.Close()
	if s := <-state; s.State != svc.StopPending {
		t.Fatalf("stop: %v", s)
	}
	if code := <-ended; code != 0 || time.Since(begin) > 2*time.Second {
		t.Fatalf("ended with %d after %s", code, time.Since(begin))
	}
}

func TestUpdateFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Update")
	for _, bad := range []string{"", "1", "../1.2", "1.2/../../x", "1.2 ", `1.2\x`, "1.2.3.4.5"} {
		if _, err := updateFile(dir, bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	first, err := updateFile(dir, "1.2.0")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(first, nil, 0o600)
	os.WriteFile(first+".part", nil, 0o600)
	if _, err = updateFile(dir, "1.2.0"); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(first + ".part"); err != nil {
		t.Error("an interrupted download was removed")
	}
	second, _ := updateFile(dir, "1.3")
	if _, err = os.Stat(first); err == nil || filepath.Base(second) != "MapleVPN-1.3.msi" {
		t.Error("old files stay")
	}
}
