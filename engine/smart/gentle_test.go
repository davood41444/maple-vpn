package smart

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// eleven paths, as in the app
func eleven() (lanes []*lane) {
	for i := range 4 {
		lanes = append(lanes, newLane(fmt.Sprintf("de-%d", i), 50, 2e6), newLane(fmt.Sprintf("ca-%d", i), 60, 2e6))
	}
	for i := range 3 {
		lanes = append(lanes, newLane(fmt.Sprintf("de-cdn%d", i), 60, 2e6))
	}
	return
}

func TestFewAtATime(t *testing.T) {
	lanes := eleven()
	s := setup(t, lanes...)
	until(t, 3*time.Second, "a path", func() bool { return s.tag() != "" })
	until(t, 10*time.Second, "all answers", func() bool {
		for _, l := range lanes {
			if !stateOf(s, l.Tag()).Alive {
				return false
			}
		}
		return true
	})
	time.Sleep(3 * time.Second) // the downloads that follow
	for _, l := range lanes {
		l.dials.Store(0)
	}
	done := make(chan struct{})
	go func() { s.everyone(context.Background(), 3*time.Second); close(done) }()
	time.Sleep(turnGap / 2)
	n := int64(0)
	for _, l := range lanes {
		n += l.dials.Load()
	}
	if n > atOnce+1 { // a page of the user may be among them
		t.Errorf("%d new connections in one moment", n)
	}
	<-done
	for _, l := range lanes {
		if l.dials.Load() == 0 {
			t.Error(l.Tag(), " was not asked")
		}
	}
}

func TestOrderOfTurns(t *testing.T) {
	s := setup(t, eleven()...)
	list := s.turns("ca-2", "de-cdn1")
	if list[0].Tag != "ca-2" || list[1].Site != "de" || list[2].Tag != "de-cdn1" || list[3].Site != "ca" {
		t.Error(list[0].Tag, list[1].Tag, list[2].Tag)
	}
	seen := map[string]bool{}
	for i, p := range list {
		seen[p.Tag] = true
		if (p.Penalty > 0) != (i >= 9 || i == 2) {
			t.Error(p.Tag, " at ", i)
		}
	}
	if len(seen) != 11 {
		t.Error(len(seen), " paths")
	}
}

// Only the last one in the row works: nobody should wait for long.
func TestLastOneWorks(t *testing.T) {
	lanes := eleven()
	for _, l := range lanes[:10] {
		l.dead.Store(true)
	}
	s := setup(t, lanes...)
	took := until(t, 5*time.Second, "the only path", func() bool { return s.tag() == lanes[10].Tag() })
	t.Log("connected after ", took)
	if took > 3500*time.Millisecond {
		t.Error("too slow")
	}
}
