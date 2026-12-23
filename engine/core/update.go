package core

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// UpdateURL and UpdateKey are set by the build scripts. Only a list signed with our private key is accepted, no matter
// where it came from.
var UpdateURL, UpdateKey string

type UpdateFile struct {
	URL    string `json:"url"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type Update struct {
	Code    int                   `json:"code"`
	Version string                `json:"version"`
	Notes   map[string]string     `json:"notes"`
	Files   map[string]UpdateFile `json:"files"`

	mirror string // the panel keeps a copy of the files, for when the public server is blocked
}

func verifyUpdate(envelope []byte, key string) (*Update, error) {
	var e struct{ Payload, Sig string }
	if err := json.Unmarshal(envelope, &e); err != nil {
		return nil, err
	}
	public, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(public) != ed25519.PublicKeySize {
		return nil, errors.New("no update key")
	}
	sig, err := base64.StdEncoding.DecodeString(e.Sig)
	if err != nil || !ed25519.Verify(public, []byte(e.Payload), sig) {
		return nil, errors.New("bad signature")
	}
	u := &Update{}
	return u, json.Unmarshal([]byte(e.Payload), u)
}

// SignUpdate is used by the release script.
func SignUpdate(payload, seed []byte) ([]byte, error) {
	if len(seed) != ed25519.SeedSize {
		return nil, errors.New("bad key")
	}
	sig := ed25519.Sign(ed25519.NewKeyFromSeed(seed), payload)
	return json.Marshal(map[string]string{"payload": string(payload), "sig": base64.StdEncoding.EncodeToString(sig)})
}

// CheckUpdate returns the newest version if it is newer than this one and has a file for this device, else nil.
func CheckUpdate(dir, file string) (*Update, error) {
	var hints map[string][]string
	addresses := []string{}
	if UpdateURL != "" {
		addresses = append(addresses, UpdateURL)
	}
	mirror := ""
	if p, err := LoadProfile(dir); err == nil {
		hints = p.Hosts
		if i := strings.LastIndex(p.Update, "/"); i > 0 {
			mirror = p.Update[:i+1]
		}
		if p.Update != "" && p.Update != UpdateURL {
			addresses = append(addresses, p.Update)
		}
	}
	mine, _ := strconv.Atoi(Code)
	err := errors.New("no update address")
	for _, a := range addresses {
		var body []byte
		c := newClient(hints, false)
		c.agent = "MapleVPN" // the public download server learns nothing about the phone
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		body, err = c.do(ctx, "GET", a, nil, 256<<10)
		cancel()
		c.http.CloseIdleConnections()
		if err != nil {
			continue
		}
		var u *Update
		if u, err = verifyUpdate(body, UpdateKey); err != nil {
			continue
		}
		if f, ok := u.Files[file]; !ok || f.URL == "" || u.Code <= mine {
			return nil, nil
		}
		u.mirror = mirror
		return u, nil
	}
	return nil, err
}

// Progress of the running download in percent.
var Progress atomic.Int32

// Download stores the file of an update at target, continuing an interrupted download, and checks its content.
func (u *Update) Download(file, target string) error {
	f, ok := u.Files[file]
	if !ok {
		return errors.New("no file for this device")
	}
	Progress.Store(0)
	if sum, _ := fileSum(target); sum == f.SHA256 {
		Progress.Store(100)
		return nil
	}
	part := target + ".part"
	var err error
	for attempt := range 6 {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * 2 * time.Second)
		}
		source := f.URL
		if u.mirror != "" && attempt%2 == 1 {
			source = u.mirror + path.Base(f.URL)
		}
		if err = fetchPart(f, source, part); err == nil {
			break
		}
	}
	if err != nil {
		return err
	}
	if sum, err := fileSum(part); err != nil || sum != f.SHA256 {
		os.Remove(part)
		return errors.New("damaged download")
	}
	Progress.Store(100)
	os.Remove(target)
	return os.Rename(part, target)
}

func fetchPart(f UpdateFile, source, part string) error {
	have := int64(0)
	if i, err := os.Stat(part); err == nil {
		if have = i.Size(); have >= f.Size {
			os.Remove(part)
			have = 0
		}
	}
	c := newClient(nil, false)
	defer c.http.CloseIdleConnections()
	req, err := http.NewRequest("GET", source, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "MapleVPN")
	if have > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	resp, err := c.http.Do(req.WithContext(ctx))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if resp.StatusCode == http.StatusOK {
		flags, have = os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0
	} else if resp.StatusCode != http.StatusPartialContent {
		return statusError(resp.StatusCode)
	}
	out, err := os.OpenFile(part, flags, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	stall := time.AfterFunc(30*time.Second, cancel) // give up on a silent connection, the next attempt continues
	defer stall.Stop()
	block := make([]byte, 64<<10)
	for {
		n, err := resp.Body.Read(block)
		if n > 0 {
			stall.Reset(30 * time.Second)
			if _, werr := out.Write(block[:n]); werr != nil {
				return werr
			}
			if have += int64(n); have > f.Size {
				return errors.New("too large")
			}
			Progress.Store(int32(have * 99 / max(f.Size, 1)))
		}
		if err == io.EOF {
			if have < f.Size {
				return io.ErrUnexpectedEOF
			}
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func fileSum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
