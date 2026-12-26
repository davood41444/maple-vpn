package smart

import (
	"context"
	"strings"
	"time"
)

// The user may choose one path by hand. "Prefer" then is Pin + the name of the path without "~2": the same server over
// another address is the same path to the user. It is kept even when it is slow, because the user wants it. When it dies
// the others help out, and it comes back as soon as it answers again.
const Pin = "path:"

func family(tag string) string {
	name, _, _ := strings.Cut(tag, "~")
	return name
}

func (p *path) is(prefer string) bool { return Pin+family(p.Tag) == prefer }

// known drops a choice that means nothing here, such as a path of another subscription.
func (o Options) known(prefer string) string {
	for _, p := range o.Paths {
		if prefer == p.Site || prefer == p.Tag || prefer == Pin+family(p.Tag) {
			return prefer
		}
	}
	return ""
}

func (s *Smart) pinned() bool { return strings.HasPrefix(s.prefer, Pin) } // under mu

// toPinned moves to the path that the user chose, if there is one and it answers. asked: the user is waiting for it.
func (s *Smart) toPinned(ctx context.Context, asked bool) {
	s.mu.Lock()
	var list []*path
	if s.pinned() && (s.active == nil || !s.active.is(s.prefer)) {
		for _, p := range s.paths {
			if p.is(s.prefer) && (asked || time.Now().After(p.benched)) {
				list = append(list, p)
			}
		}
	}
	want := s.prefer
	s.mu.Unlock()
	if len(list) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	answers := make(chan *path, len(list))
	for _, p := range list {
		go func() {
			if _, err := s.ping(ctx, p, true); err != nil {
				p = nil
			}
			answers <- p
		}()
	}
	for range list {
		if p := <-answers; p != nil {
			s.mu.Lock()
			still := s.prefer == want && s.run != nil && s.run.Err() == nil
			s.mu.Unlock()
			if still {
				s.use(p, "chosen", asked, 0, 0)
			}
			return
		}
	}
}

// Idle: nobody has used the VPN for a while.
func (s *Smart) Idle() bool { return s.ms()-s.lastUse.Load() > idleAfter }
