// The other end of ../xhttp: a small web server behind the CDN. It puts the web requests of a tunnel together again and
// hands the tunnel to the WebSocket door that the server already has. Users, their limits and the counting stay there.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sagernet/ws"
	"github.com/sagernet/ws/wsutil"
)

const (
	postMax  = 1 << 20          // bytes of one post
	ahead    = 32               // posts that may wait for an earlier one
	meetTime = 20 * time.Second // the posts of a tunnel must meet their download
	tunnels  = 4000
)

type bridge struct {
	path string // /secret/
	door string // ws://127.0.0.1:2082/...

	mu   sync.Mutex
	open map[string]*tunnel
}

type tunnel struct {
	mu   sync.Mutex
	more *sync.Cond
	next uint64
	wait map[uint64][]byte
	met  bool // the download is here
	over bool
}

func (b *bridge) find(id string) *tunnel {
	b.mu.Lock()
	defer b.mu.Unlock()
	t := b.open[id]
	if t == nil {
		if len(b.open) >= tunnels {
			return nil
		}
		t = &tunnel{wait: map[uint64][]byte{}}
		t.more = sync.NewCond(&t.mu)
		b.open[id] = t
		time.AfterFunc(meetTime, func() {
			t.mu.Lock()
			alone := !t.met
			t.mu.Unlock()
			if alone {
				b.end(id, t)
			}
		})
	}
	return t
}

func (b *bridge) end(id string, t *tunnel) {
	b.mu.Lock()
	if b.open[id] == t {
		delete(b.open, id)
	}
	b.mu.Unlock()
	t.mu.Lock()
	t.over, t.wait = true, nil
	t.more.Broadcast()
	t.mu.Unlock()
}

func (b *bridge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rest, ours := strings.CutPrefix(r.URL.Path, b.path)
	id, seq, post := strings.Cut(rest, "/")
	if !ours || len(id) != 36 || post != (r.Method == http.MethodPost) || !post && r.Method != http.MethodGet || !padded(r) {
		http.NotFound(w, r)
		return
	}
	t := b.find(id)
	if t == nil {
		http.Error(w, "busy", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	if post {
		n, err := strconv.ParseUint(seq, 10, 63)
		if err != nil || !t.put(r, n) {
			http.NotFound(w, r)
		}
		return
	}
	t.mu.Lock()
	twice := t.met || t.over
	t.met = true
	t.mu.Unlock()
	if twice {
		http.NotFound(w, r)
		return
	}
	defer b.end(id, t)
	b.carry(w, r, t)
}

// padded: a request of our own client says in its Referer how much was added to hide its length.
func padded(r *http.Request) bool {
	u, err := url.Parse(r.Referer())
	if err != nil {
		return false
	}
	n := len(u.Query().Get("x_padding"))
	return n >= 100 && n <= 1000
}

func (t *tunnel) put(r *http.Request, n uint64) bool {
	data, err := io.ReadAll(io.LimitReader(r.Body, postMax+1))
	if err != nil || len(data) > postMax {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.over || n < t.next || n > t.next+ahead {
		return false
	}
	t.wait[n] = data
	t.more.Broadcast()
	for !t.over && n >= t.next+ahead/4 { // slows a fast sender down to the speed of the door
		t.more.Wait()
	}
	return !t.over
}

// take returns the next piece of the upload.
func (t *tunnel) take() []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	for {
		if t.over {
			return nil
		}
		if data, here := t.wait[t.next]; here {
			delete(t.wait, t.next)
			t.next++
			t.more.Broadcast()
			return data
		}
		t.more.Wait()
	}
}

func (b *bridge) carry(w http.ResponseWriter, r *http.Request, t *tunnel) {
	from := r.Header.Get("CF-Connecting-IP")
	if net.ParseIP(from) == nil {
		from, _, _ = net.SplitHostPort(r.RemoteAddr)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	door, early, _, err := ws.Dialer{Header: ws.HandshakeHeaderHTTP{"X-Forwarded-For": {from}, "Host": {r.Host}}}.Dial(ctx, b.door)
	if err != nil {
		log.Print("door: ", err)
		http.Error(w, "", http.StatusBadGateway)
		return
	}
	defer door.Close()
	stop := context.AfterFunc(r.Context(), func() { door.Close() }) // the client has gone
	defer stop()
	w.Header().Set("Content-Type", "text/event-stream") // a CDN passes these on at once
	w.WriteHeader(http.StatusOK)
	out := http.NewResponseController(w)
	out.Flush()
	go func() {
		defer door.Close()
		for data := t.take(); data != nil; data = t.take() {
			if len(data) > 0 && wsutil.WriteClientBinary(door, data) != nil {
				return
			}
		}
	}()
	var in io.Reader = door
	if early != nil {
		in = io.MultiReader(early, door)
	}
	frames := &wsutil.Reader{Source: in, State: ws.StateClientSide, SkipHeaderCheck: true}
	buffer := make([]byte, 32<<10)
	for {
		head, err := frames.NextFrame()
		if err != nil || head.OpCode == ws.OpClose {
			return
		}
		if head.OpCode.IsControl() {
			if frames.Discard() != nil {
				return
			}
			continue
		}
		for {
			n, err := frames.Read(buffer)
			if n > 0 {
				if _, e := w.Write(buffer[:n]); e != nil || out.Flush() != nil {
					return
				}
			}
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return
			}
		}
	}
}

func main() {
	listen := flag.String("listen", "127.0.0.1:2084", "where the CDN connects")
	path := flag.String("path", "", "secret folder, for example /files/a1b2")
	door := flag.String("door", "", "WebSocket door of the server: ws://127.0.0.1:2082/its/path")
	cert, key := flag.String("cert", "", "certificate, for a CDN that wants TLS"), flag.String("key", "", "its key")
	flag.Parse()
	if len(strings.Trim(*path, "/")) < 8 || *door == "" {
		log.Fatal("-path (at least 8 letters) and -door are needed")
	}
	b := &bridge{path: "/" + strings.Trim(*path, "/") + "/", door: *door, open: map[string]*tunnel{}}
	s := &http.Server{Addr: *listen, Handler: b, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 16 << 10,
		TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12}, ErrorLog: log.New(io.Discard, "", 0)}
	log.Print("listening on ", *listen)
	if *cert != "" {
		log.Fatal(s.ListenAndServeTLS(*cert, *key))
	}
	log.Fatal(s.ListenAndServe())
}
