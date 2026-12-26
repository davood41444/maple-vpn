package smart

import (
	"testing"
	"time"
)

// The user chooses a slower path by hand: it is used at once, kept, left when it dies, and taken again when it is back.
func TestChosenPath(t *testing.T) {
	t.Parallel()
	a, b, c := newLane("de-a", 60, 3e6), newLane("mt-b", 160, 8e5), newLane("mt-c", 110, 2e6)
	s := setup(t, a, b, c)
	until(t, 5*time.Second, "start", func() bool { return s.tag() == "de-a" })
	stop := make(chan struct{})
	defer close(stop)
	surf(s, 20_000, stop)
	s.SetPrefer("path:mt-b")
	until(t, 5*time.Second, "moved to the chosen path", func() bool { return s.tag() == "mt-b" })
	for range 20 {
		time.Sleep(time.Second)
		if s.tag() != "mt-b" {
			t.Fatal("left the chosen path although it works, for", s.tag())
		}
	}
	b.dead.Store(true)
	until(t, 12*time.Second, "left the dead path", func() bool { return s.tag() != "mt-b" && s.Status(false).State == "on" })
	b.dead.Store(false)
	until(t, 150*time.Second, "back on the chosen path", func() bool { return s.tag() == "mt-b" })
	s.SetPrefer("")
	until(t, 15*time.Second, "automatic again", func() bool { return s.tag() == "de-a" })
}

func TestUnknownChoice(t *testing.T) {
	t.Parallel()
	s := setup(t, newLane("de-a", 60, 3e6), newLane("mt-b", 120, 2e6))
	s.SetPrefer("path:other")
	if p := s.Status(false).Prefer; p != "" {
		t.Fatal("kept a path that does not exist:", p)
	}
}
