package core

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/sagernet/sing-box/protocol/smart"
)

func TestSeveralServers(t *testing.T) {
	dir := t.TempDir()
	own, a, b := "https://vpn.example/s/abcdefgh", "ss://YWVzLTI1Ni1nY206c2VjcmV0@1.2.3.4:8388#One", "ss://YWVzLTI1Ni1nY206c2VjcmV0@5.6.7.8:8388"
	// what version 1.3 has left
	os.WriteFile(filepath.Join(dir, profileName), []byte(`{"v":1,"name":"me","config":{"outbounds":[]}}`), 0o600)
	used := func() string {
		p, err := LoadProfile(dir)
		if err != nil {
			t.Fatal(err)
		}
		return p.Name + p.Host
	}
	open := func(link string) {
		t.Helper()
		if _, err := Open(dir, link, true); err != nil {
			t.Fatal(link, err)
		}
	}
	open(own) // when the app starts
	open(a)
	if used() != "One1.2.3.4" {
		t.Fatal(used())
	}
	open(b)
	open(own) // without asking the panel, which does not exist
	if used() != "me" {
		t.Fatal(used())
	}
	if _, changed, err := Fetch(dir, a, false); err != nil || changed || used() != "me" { // a late answer
		t.Fatal("replaced the server in use", changed, err)
	}
	Forget(dir, own)
	open(b)
	open(own)
	Forget(dir, a)
	if lastOf(dir, a) != nil || lastOf(dir, b) == nil {
		t.Fatal("forgot the wrong one")
	}
	if _, err := Open(dir, "https://", false); err == nil || used() != "me" {
		t.Fatal("a server that does not answer must not replace the one in use")
	}
}

func TestPresence(t *testing.T) {
	dir := t.TempDir()
	var lock sync.Mutex
	var heard []map[string]any
	oldPost, oldIs, look, gap := post, engineIs, hereLook, hereGap
	defer func() { post, engineIs, hereLook, hereGap = oldPost, oldIs, look, gap }()
	hereLook, hereGap = 5*time.Millisecond, 20*time.Millisecond
	idle, now := false, smart.Status{State: "searching"}
	engineIs = func() (smart.Status, bool) { lock.Lock(); defer lock.Unlock(); return now, idle }
	post = func(_ context.Context, _ map[string][]string, direct bool, address string, body []byte) error {
		lock.Lock()
		defer lock.Unlock()
		o := map[string]any{"direct": direct, "address": address}
		json.Unmarshal(body, &o)
		heard = append(heard, o)
		return nil
	}
	expect := func(what string, n int) map[string]any {
		t.Helper()
		time.Sleep(120 * time.Millisecond)
		lock.Lock()
		defer lock.Unlock()
		if len(heard) != n {
			t.Fatal(what, "heard", heard)
		}
		if n == 0 {
			return nil
		}
		return heard[n-1]
	}
	set := func(path string, quiet bool) {
		lock.Lock()
		now, idle = smart.Status{State: "on", Path: path, Site: "de"}, quiet
		lock.Unlock()
	}
	const base = "https://vpn.example/s/abcdefgh"
	Here(dir, base)
	expect("not connected yet", 0)
	Gone()
	expect("nothing to take back", 0)
	set("a", true)
	Here(dir, base)
	if o := expect("connected", 1); o["on"] != true || o["path"] != "a" || o["address"] != base+"/here" || !deviceID.MatchString(o["id"].(string)) {
		t.Fatal(o)
	}
	set("b", true)
	expect("a quiet phone says nothing", 1)
	set("b", false)
	expect("another path", 2)
	Gone()
	if o := expect("disconnected", 3); o["on"] != false || o["direct"] != true || o["id"] != heard[0]["id"] {
		t.Fatal(o)
	}
	Here(dir, "ss://x@1.2.3.4:5")
	expect("somebody else's server hears nothing", 3)
	Gone()
	expect("not even that it is over", 3)
}

func TestSettingsAfterAnUpdate(t *testing.T) {
	dir := t.TempDir()
	link := "https://vpn.example/s/abcdefgh"
	p, err := accept([]byte(`{"v":1,"name":"me","config":{"outbounds":[]}}`))
	if err != nil || store(dir, link, p) != nil {
		t.Fatal(err)
	}
	fetched := func() (int64, int64) {
		p, err := LoadProfile(dir)
		if err != nil {
			t.Fatal(err)
		}
		return p.Fetched, lastOf(dir, link).Fetched
	}
	if a, b := fetched(); a == 0 || b == 0 {
		t.Fatal("old at once")
	}
	old := Version
	defer func() { Version = old }()
	Version = "99.0.0"
	if a, b := fetched(); a != 0 || b != 0 {
		t.Fatal("still fresh after an update")
	}
	if _, err = Open(dir, link, true); err != nil { // the app starts, which must not make it fresh
		t.Fatal(err)
	}
	if a, b := fetched(); a != 0 || b != 0 {
		t.Fatal("fresh without asking")
	}
	foreign := "ss://YWVzLTI1Ni1nY206c2VjcmV0@1.2.3.4:8388#One"
	if _, err = Open(dir, foreign, true); err != nil {
		t.Fatal(err)
	}
	Version = "100.0.0"
	if a, _ := fetched(); a == 0 {
		t.Fatal("there is nobody to ask")
	}
}
