package smart

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// began starts with what would be remembered from last time.
func began(t *testing.T, state, prefer string, lanes ...*lane) *Smart {
	t.Helper()
	file := filepath.Join(t.TempDir(), "paths.json")
	if state != "" {
		os.WriteFile(file, []byte(state), 0o600)
	}
	return setupWith(t, Options{StateFile: file, Prefer: prefer}, lanes...)
}

// Everything but the last resorts is blocked, and what worked last time is among the blocked ones.
func TestBlockedStartIsQuick(t *testing.T) {
	lanes := eleven()
	for _, l := range lanes[:8] {
		l.dead.Store(true)
	}
	s := began(t, `{"net":"de-0"}`, "", lanes...)
	if took := until(t, 3*time.Second, "a last resort", func() bool { return s.tag() != "-" }); took > 900*time.Millisecond {
		t.Error("too slow: ", took)
	}
}

// The best last resort of last time is asked at once.
func TestReserveIsRemembered(t *testing.T) {
	lanes := eleven()
	for i, l := range lanes {
		l.dead.Store(i != 10)
	}
	s := began(t, `{"net":"de-0","net reserve":"de-cdn2"}`, "", lanes...)
	if took := until(t, 3*time.Second, "the only one", func() bool { return s.tag() == "de-cdn2" }); took > 900*time.Millisecond {
		t.Error("too slow: ", took)
	}
}

// The first page does not wait for the check of the path and then for its own connection, but for both at once.
func TestFirstPageHasAHeadStart(t *testing.T) {
	a, b := newLane("de-a", 200, 2e6), newLane("ca-b", 200, 2e6)
	s := began(t, `{"net":"de-a"}`, "", a, b)
	until(t, time.Second, "the likely path", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.likely != nil })
	took, ok := page(s, 1000, 5*time.Second) // 3 round trips for the check, 1 more for the page; without a head start 6
	t.Log("first page after ", took)
	if !ok || took > 1000*time.Millisecond {
		t.Error("too slow: ", took, ok)
	}
}

// A head start over a path that turns out to be blocked must not reach the app.
func TestHeadStartOnABlockedPath(t *testing.T) {
	a, b := newLane("de-a", 50, 2e6), newLane("ca-b", 50, 2e6)
	a.dead.Store(true)
	s := began(t, `{"net":"de-a"}`, "", a, b)
	until(t, time.Second, "the likely path", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.likely != nil })
	if took, ok := page(s, 1000, 5*time.Second); !ok || took > 1500*time.Millisecond {
		t.Error("too slow: ", took, ok)
	}
	until(t, time.Second, "nothing is left over", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.early == 0 })
}

// A path chosen before connecting is the first one in use, even a last resort that answers late.
func TestChosenFromTheStart(t *testing.T) {
	a, b, c := newLane("de-a", 20, 2e6), newLane("ca-b", 20, 2e6), newLane("de-cdn", 200, 2e6)
	s := began(t, `{"net":"de-a"}`, "path:de-cdn", a, b, c)
	until(t, 3*time.Second, "a path", func() bool { return s.tag() != "-" })
	if s.tag() != "de-cdn" {
		t.Error(s.tag())
	}
	if n := len(s.Status(true).Events); n != 1 {
		t.Error(n, " changes")
	}
}

// The screen must not say "connected" while the path is being changed.
func TestMovingIsShown(t *testing.T) {
	a, b := newLane("de-a", 50, 2e6), newLane("ca-b", 300, 2e6)
	s := began(t, `{"net":"de-a"}`, "", a, b)
	until(t, 3*time.Second, "a path", func() bool { return s.tag() == "de-a" })
	if s.Status(false).Moving {
		t.Error("the first path is not a change")
	}
	time.Sleep(4 * time.Second) // the comparison at the start
	s.SetPrefer("path:ca-b")
	until(t, 500*time.Millisecond, "moving", func() bool { return s.Status(false).Moving && s.tag() == "de-a" })
	until(t, 3*time.Second, "the new path", func() bool { return s.tag() == "ca-b" })
	if !s.Status(false).Moving {
		t.Error("nothing has come over the new path yet")
	}
	page(s, 1000, 3*time.Second)
	if st := s.Status(false); st.Moving || st.State != "on" {
		t.Error("the page is there: ", st.State, st.Moving)
	}
}

// The path in use dies: not "connected" until another one has taken over.
func TestDyingIsShown(t *testing.T) {
	a, b := newLane("de-a", 50, 2e6), newLane("ca-b", 400, 2e6)
	s := began(t, `{"net":"de-a"}`, "", a, b)
	stop := make(chan struct{})
	defer close(stop)
	surf(s, 20_000, stop)
	until(t, 3*time.Second, "a path", func() bool { return s.tag() == "de-a" })
	time.Sleep(5 * time.Second)
	a.dead.Store(true)
	until(t, 8*time.Second, "doubt", func() bool { st := s.Status(false); return st.Moving || st.State != "on" })
	until(t, 5*time.Second, "the other path", func() bool { st := s.Status(false); return s.tag() == "ca-b" && st.State == "on" && !st.Moving })
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.leaving != 0 {
		t.Error(s.leaving, " left")
	}
}

// A little faster is no reason to move right after the start.
func TestNoMoveForALittle(t *testing.T) {
	a, b := newLane("de-a", 50, 1.0e6), newLane("ca-b", 50, 1.1e6)
	s := began(t, `{"net":"de-a"}`, "", a, b)
	until(t, 3*time.Second, "a path", func() bool { return s.tag() == "de-a" })
	time.Sleep(4 * time.Second)
	if s.tag() != "de-a" {
		t.Error("moved to ", s.tag())
	}
}
