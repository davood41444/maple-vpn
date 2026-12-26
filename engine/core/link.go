package core

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

var (
	httpsLink = regexp.MustCompile(`https://[^\s"'<>\x{200c}\x{200f}]+`)
	tokenPath = regexp.MustCompile(`^(.*/s/[A-Za-z0-9_-]{8,})(?:/.*)?$`)
)

// ParseLink accepts whatever a user may paste or scan: the plain link, a sing-box, Hiddify or Maple import link, or a
// whole chat message around it. It returns the address of the subscription without the file name at the end. Links to
// servers of other people (foreign.go) come back as they are, one per line.
func ParseLink(text string) (string, error) {
	text = strings.TrimSpace(text)
	if links := foreignLinks(text); len(links) > 0 {
		return strings.Join(links, "\n"), nil
	}
	for range 3 { // import links carry the real one inside
		u, err := url.Parse(text)
		if err != nil || u.Scheme == "https" || u.Scheme == "http" || u.Scheme == "" {
			break
		}
		if inner := u.Query().Get("url"); inner != "" {
			text = inner
			continue
		}
		if i := strings.Index(text, "https"); i > 0 { // hiddify://import/https://...
			if text = text[i:]; strings.HasPrefix(text, "https%3A") {
				text, _ = url.PathUnescape(text)
			}
			continue
		}
		break
	}
	text = strings.ReplaceAll(text, `\/`, "/")
	for _, candidate := range httpsLink.FindAllString(text, -1) {
		u, err := url.Parse(strings.TrimRight(candidate, ".,;)]}"))
		if err != nil || u.Host == "" {
			continue
		}
		if m := tokenPath.FindStringSubmatch(u.Path); m != nil {
			return "https://" + u.Host + m[1], nil
		}
	}
	return "", errors.New("bad link")
}
