package smart

import (
	"strings"
	"time"

	M "github.com/sagernet/sing/common/metadata"
)

// via: the path for one connection. It is p, unless the website refuses the server where p leaves and another path that
// works now leaves somewhere better. A country or a path that the user has chosen counts more.
func (s *Smart) via(p *path, destination M.Socksaddr) *path {
	if len(s.options.Via) == 0 || !destination.IsDomain() {
		return p
	}
	site := s.options.siteFor(destination.Fqdn)
	if site == "" || site == p.Site {
		return p
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.prefer != "" {
		return p
	}
	var best *path
	now := time.Now()
	for _, q := range s.paths {
		if q.Site == site && q.alive && now.After(q.benched) && (best == nil || q.cost("") < best.cost("")) {
			best = q
		}
	}
	if best == nil {
		return p
	}
	return best
}

func (o Options) siteFor(name string) string {
	name = strings.ToLower(strings.TrimSuffix(name, "."))
	for site, names := range o.Via {
		for _, n := range names {
			if name == n || strings.HasSuffix(name, "."+n) {
				return site
			}
		}
	}
	return ""
}
