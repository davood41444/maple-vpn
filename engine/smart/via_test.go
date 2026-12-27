package smart

import (
	"testing"
	"time"

	M "github.com/sagernet/sing/common/metadata"
)

// A website that refuses the faster server goes through the other one, everything else does not.
func TestVia(t *testing.T) {
	t.Parallel()
	a, b := newLane("de-a", 60, 3e6), newLane("ca-b", 160, 2e6)
	s := setup(t, a, b)
	s.options.Via = map[string][]string{"ca": {"refused.test"}}
	until(t, 5*time.Second, "start", func() bool { return s.tag() == "de-a" })
	to := func(name string) string { return s.via(s.current(), M.ParseSocksaddrHostPort(name, 443)).Tag }
	until(t, 10*time.Second, "the other server answers", func() bool { return to("www.Refused.test") == "ca-b" })
	for name, want := range map[string]string{"refused.test": "ca-b", "notrefused.test": "de-a", "other.test": "de-a", "10.1.2.3": "de-a"} {
		if got := to(name); got != want {
			t.Error(name, "leaves through", got)
		}
	}
	s.SetPrefer("path:de-a")
	if got := to("refused.test"); got != "de-a" {
		t.Error("the user's own choice did not count:", got)
	}
	s.SetPrefer("")
	s.mu.Lock()
	for _, p := range s.paths {
		if p.Site == "ca" {
			p.alive = false
		}
	}
	s.mu.Unlock()
	if got := to("refused.test"); got != "de-a" {
		t.Error("used a path that does not work:", got)
	}
}
