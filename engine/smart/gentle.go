package smart

import (
	"context"
	"sort"
	"time"
)

// Many new connections in one moment look like a scan, and some networks in Iran then close the way for minutes. So the
// paths are not asked all at once: a few, then one more every moment.
const (
	atOnce  = 3
	turnGap = 200 * time.Millisecond
)

// turns is the order in which the paths are asked: the one that is most likely to be used, then those that are not a
// last resort, and never twice in a row the same server if there is a choice. One last resort is among the first ones all
// the same, reserve if it is there: where everything else is blocked nobody should have to wait for it.
func (s *Smart) turns(likely, reserve string) []*path {
	s.mu.Lock()
	defer s.mu.Unlock()
	if likely == "" && s.active != nil {
		likely = s.active.Tag
	}
	left := append([]*path(nil), s.paths...)
	sort.SliceStable(left, func(i, j int) bool {
		if a, b := left[i].Tag == likely, left[j].Tag == likely; a != b {
			return a
		}
		return left[i].Penalty < left[j].Penalty
	})
	list := make([]*path, 0, len(left))
	for len(left) > 0 {
		n := 0
		if len(list) > 0 {
			for i, p := range left {
				if p.Penalty == left[0].Penalty && p.Site != list[len(list)-1].Site {
					n = i
					break
				}
			}
		}
		list = append(list, left[n])
		left = append(left[:n], left[n+1:]...)
	}
	at := -1
	for i, p := range s.paths { // in the order of the panel
		if p.Penalty > 0 && p.Tag != likely && (at < 0 || p.Tag == reserve) {
			at = i
		}
	}
	for i := atOnce; at >= 0 && i < len(list); i++ {
		if list[i] == s.paths[at] {
			copy(list[atOnce:i+1], list[atOnce-1:i])
			list[atOnce-1] = s.paths[at]
			break
		}
	}
	return list
}

// lastTurn: how long it takes until n paths have been asked.
func lastTurn(n int) time.Duration { return turnGap * time.Duration(max(0, n-atOnce)) }

// myTurn waits for the turn of path number n. It is false when nobody wants to know any more.
func myTurn(ctx context.Context, n int) bool {
	if n < atOnce {
		return ctx.Err() == nil
	}
	t := time.NewTimer(lastTurn(n + 1))
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}
