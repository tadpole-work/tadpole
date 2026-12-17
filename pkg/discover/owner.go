package discover

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/net/publicsuffix"

	"tadpole.work/tadpole/pkg/source"
)

var ownerFiller = map[string]bool{"jobs": true, "job": true, "careers": true, "career": true, "at": true, "the": true, "join": true,
	"us": true, "work": true, "working": true, "with": true, "open": true, "positions": true, "vacancies": true, "current": true,
	"openings": true, "opportunities": true, "home": true, "page": true, "site": true, "board": true, "team": true, "our": true}

func (d Discoverer) ownedBy(ctx context.Context, b Board, host string) error {
	src, err := d.Sources.Get(b.ATS)
	if err != nil {
		return err
	}
	finder, ok := src.(source.OwnerFinder)
	if !ok {
		return nil
	}
	owner, err := finder.Owner(ctx, b.BoardSlug)
	if err != nil {
		return fmt.Errorf("%s board %q: could not confirm who runs it: %w", b.ATS, b.BoardSlug, err)
	}
	if ownerMatches(owner, host) {
		return nil
	}
	who := strconv.Quote(strings.TrimSpace(owner.Name))
	if len(ownerWords(owner.Name)) == 0 {
		who = "an unnamed employer"
	}
	return fmt.Errorf("%s board %q belongs to %s, not %s", b.ATS, b.BoardSlug, who, registrable(host))
}

func ownerMatches(o source.Owner, host string) bool {
	site := registrable(host)
	for _, h := range o.Hosts {
		if registrable(h) == site {
			return true
		}
	}
	words := ownerWords(o.Name)
	name := strings.Join(words, "")
	for _, label := range slugsFromHost(host) {
		label = strings.ReplaceAll(label, "-", "")
		if name == "" || label == "" {
			continue
		}
		if len(name) >= 4 && strings.HasPrefix(label, name) {
			return true
		}
		prefix := ""
		for _, w := range words {
			if prefix += w; prefix == label {
				return true
			}
		}
	}
	return false
}

func ownerWords(name string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	}) {
		if !ownerFiller[w] {
			out = append(out, w)
		}
	}
	return out
}

func registrable(host string) string {
	host = strings.TrimPrefix(strings.ToLower(host), "www.")
	if site, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil {
		return site
	}
	return host
}
