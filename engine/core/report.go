package core

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var (
	maskHost = regexp.MustCompile(`\b(?:[A-Za-z0-9_-]+\.)+[A-Za-z]{2,}\b(:\d+)?`)
	maskIP   = regexp.MustCompile(`\b\d{1,3}(?:\.\d{1,3}){3}\b|\[?[0-9a-fA-F]{0,4}(?::[0-9a-fA-F]{0,4}){3,}\]?`)
	ansi     = regexp.MustCompile("\x1b\\[[0-9;]*m")
)

// logTail returns the last lines of the engine's log without any address or website.
func logTail(dir string, n int) []string {
	b, err := os.ReadFile(filepath.Join(dir, logName))
	if err != nil {
		return nil
	}
	lines := strings.Split(strings.TrimSpace(ansi.ReplaceAllString(string(b), "")), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	for i, l := range lines {
		lines[i] = maskIP.ReplaceAllString(maskHost.ReplaceAllString(l, "<host>$1"), "<ip>")
	}
	return lines
}

// Report sends the state of the paths and the last technical errors to the panel. The user starts it by hand.
func Report(dir, base, device, note string) error {
	if isForeign(base) {
		return errors.New("nobody to tell") // and the link is nobody's business
	}
	p, _ := LoadProfile(dir)
	var hints map[string][]string
	if p != nil {
		hints = p.Hosts
	}
	body, _ := json.Marshal(map[string]any{
		"app": Version, "platform": Platform, "system": System, "device": device, "note": note, "time": time.Now().Unix(),
		"uptime": uptime(), "status": json.RawMessage(Status(true)), "log": logTail(dir, 60),
		"aes": cipherSpeed(),
	})
	err := errors.New("network")
	for _, direct := range []bool{false, true} {
		c := newClient(hints, direct)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		_, err = c.do(ctx, "POST", base+"/report", body, 64<<10)
		cancel()
		c.http.CloseIdleConnections()
		if err == nil || !Running() {
			break
		}
	}
	return err
}

func uptime() int64 {
	if t := Started(); t > 0 {
		return time.Now().Unix() - t
	}
	return 0
}

// cipherSpeed measures AES in MB/s. Below 100 the processor's AES instructions are not in use, see mobile/features.c.
func cipherSpeed() int {
	block, _ := aes.NewCipher(make([]byte, 16))
	c, _ := cipher.NewGCM(block)
	packet, nonce := make([]byte, 1400, 1416), make([]byte, c.NonceSize())
	begin, done := time.Now(), 0
	for time.Since(begin) < 20*time.Millisecond {
		c.Seal(packet[:0], nonce, packet, nil)
		done += len(packet)
	}
	return int(float64(done) / time.Since(begin).Seconds() / 1e6)
}
