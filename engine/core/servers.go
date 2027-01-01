package core

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// The user may keep several servers: our own subscription and those of other people. profile.json is the one in use. What
// is known of each is kept beside it, so that the user can go back to one whose panel cannot be reached right now.

const currentName = "current" // whose profile.json is

var storing sync.Mutex

func key(link string) string {
	sum := sha256.Sum256([]byte(link))
	return hex.EncodeToString(sum[:8])
}

func keptName(dir, link string) string { return filepath.Join(dir, "server-"+key(link)+".json") }

// isCurrent: an update of a server that the user has left meanwhile must not replace the one in use.
func isCurrent(dir, link string) bool {
	b, err := os.ReadFile(filepath.Join(dir, currentName))
	return err != nil || string(b) == key(link) // no such file: stored by a version that knew only one
}

// lastOf is what is stored of this server.
func lastOf(dir, link string) *Profile {
	b, err := os.ReadFile(keptName(dir, link))
	if err == nil {
		p := &Profile{}
		if json.Unmarshal(b, p) == nil && len(p.Config) > 0 {
			p.age()
			return p
		}
	}
	if isCurrent(dir, link) {
		if p, err := LoadProfile(dir); err == nil {
			return p
		}
	}
	return nil
}

func store(dir, link string, p *Profile) error {
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	storing.Lock()
	defer storing.Unlock()
	if isCurrent(dir, link) {
		if err = writeFile(filepath.Join(dir, profileName), b); err != nil {
			return err
		}
	}
	return writeFile(keptName(dir, link), b)
}

// Open makes link the server in use. cached: when something is stored of it, that is good enough.
func Open(dir, link string, cached bool) (p *Profile, err error) {
	link = strings.TrimSpace(link)
	if cached {
		p = lastOf(dir, link)
	}
	if p == nil {
		if p, _, err = Fetch(dir, link, false); err != nil {
			return nil, err
		}
	}
	storing.Lock()
	err = writeFile(filepath.Join(dir, currentName), []byte(key(link)))
	storing.Unlock()
	if err != nil {
		return nil, err
	}
	return p, store(dir, link, p)
}

// Forget removes what is stored of a server that is not in use.
func Forget(dir, link string) {
	storing.Lock()
	defer storing.Unlock()
	if _, err := os.Stat(filepath.Join(dir, currentName)); err == nil && !isCurrent(dir, link) {
		os.Remove(keptName(dir, link))
	}
}
