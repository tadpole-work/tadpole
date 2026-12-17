package source

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"tadpole.work/tadpole/pkg/fetch"
)

type robotsRule struct {
	allow   bool
	length  int
	pattern *regexp.Regexp
}

type robotsRules struct {
	rules    []robotsRule
	sitemaps []string
}

func parseRobots(body []byte) robotsRules {
	type group struct {
		agents []string
		rules  []robotsRule
	}
	var groups []*group
	var cur *group
	var out robotsRules
	lastWasAgent := false
	sc := bufio.NewScanner(bytes.NewReader(body))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line, _, _ := strings.Cut(sc.Text(), "#")
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key, val = strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(val)
		switch key {
		case "user-agent":
			if !lastWasAgent || cur == nil {
				cur = &group{}
				groups = append(groups, cur)
			}
			cur.agents = append(cur.agents, strings.ToLower(val))
			lastWasAgent = true
			continue
		case "allow", "disallow":
			if cur != nil && val != "" {
				cur.rules = append(cur.rules, robotsRule{allow: key == "allow", length: len(val), pattern: robotsPattern(val)})
			}
		case "sitemap":
			out.sitemaps = append(out.sitemaps, val)
		}
		lastWasAgent = false
	}
	for _, want := range []string{"tadpole-bot", "*"} {
		for _, g := range groups {
			if slices.ContainsFunc(g.agents, func(a string) bool { return a == want || (want != "*" && a == "tadpole") }) {
				out.rules = append(out.rules, g.rules...)
			}
		}
		if len(out.rules) > 0 || slices.ContainsFunc(groups, func(g *group) bool { return slices.Contains(g.agents, want) }) {
			break
		}
	}
	return out
}

func robotsPattern(p string) *regexp.Regexp {
	anchored := strings.HasSuffix(p, "$")
	p = strings.TrimSuffix(p, "$")
	re := "^" + strings.ReplaceAll(regexp.QuoteMeta(p), `\*`, ".*")
	if anchored {
		re += "$"
	}
	return regexp.MustCompile(re)
}

func (r robotsRules) allowed(u *url.URL) bool {
	target := u.EscapedPath()
	if target == "" {
		target = "/"
	}
	if u.RawQuery != "" {
		target += "?" + u.RawQuery
	}
	if target == "/robots.txt" {
		return true
	}
	best, allow := -1, true
	for _, rule := range r.rules {
		if !rule.pattern.MatchString(target) {
			continue
		}
		if rule.length > best || (rule.length == best && rule.allow) {
			best, allow = rule.length, rule.allow
		}
	}
	return allow
}

func (c *genericCrawl) loadRobots(ctx context.Context) error {
	_, err := c.robotsFor(ctx, c.listing)
	return err
}

func (c *genericCrawl) robotsFor(ctx context.Context, u *url.URL) (robotsRules, error) {
	host := strings.ToLower(u.Host)
	if r, ok := c.robots[host]; ok {
		return r, nil
	}
	if c.robots == nil {
		c.robots = map[string]robotsRules{}
	}
	ru := url.URL{Scheme: u.Scheme, Host: u.Host, Path: "/robots.txt"}
	if c.g.Wait != nil {
		if err := c.g.Wait(ctx, u.Host); err != nil {
			return robotsRules{}, err
		}
	}
	c.pages = append(c.pages, ru.String())
	res, err := c.g.Client.GetText(ctx, ru.String())
	var r robotsRules
	switch {
	case err != nil && !errors.Is(err, fetch.ErrTooLarge):
		return robotsRules{}, fmt.Errorf("robots.txt on %s: %w", u.Host, err)
	case res.Status == http.StatusOK:
		r = parseRobots(res.Body)
	case res.Status >= 400 && res.Status < 500:
	default:
		return robotsRules{}, fmt.Errorf("robots.txt on %s answered HTTP %d", u.Host, res.Status)
	}
	c.robots[host] = r
	return r, nil
}

func (c *genericCrawl) allowed(ctx context.Context, u *url.URL) bool {
	r, err := c.robotsFor(ctx, u)
	return err == nil && r.allowed(u)
}

type sitemapEntry struct {
	loc     string
	lastmod time.Time
}

func (c *genericCrawl) sitemapJobURLs(ctx context.Context) ([]string, error) {
	r, err := c.robotsFor(ctx, c.listing)
	if err != nil {
		return nil, err
	}
	queue := slices.Clone(r.sitemaps)
	if len(queue) == 0 {
		queue = []string{(&url.URL{Scheme: c.listing.Scheme, Host: c.listing.Host, Path: "/sitemap.xml"}).String()}
	}
	seen := map[string]bool{}
	var entries []sitemapEntry
	for docs := 0; len(queue) > 0 && docs < genericMaxSitemaps && len(entries) < genericMaxSitemapURLs; {
		next := queue[0]
		queue = queue[1:]
		su, err := url.Parse(next)
		if err != nil || seen[su.String()] || !c.sameSite(su) || !c.allowed(ctx, su) {
			continue
		}
		seen[su.String()] = true
		docs++
		res, body, err := c.get(ctx, su.String(), true)
		if err != nil {
			return nil, fmt.Errorf("sitemap: %w", err)
		}
		if res.Status != StatusOK {
			continue
		}
		children, urls, err := parseSitemap(body)
		if err != nil {
			continue
		}
		slices.SortStableFunc(children, func(a, b string) int { return jobScore(b) - jobScore(a) })
		queue = append(children, queue...)
		entries = append(entries, urls...)
	}

	listingPath := strings.TrimSuffix(c.listing.Path, "/")
	var keep []sitemapEntry
	for _, e := range entries {
		u, err := url.Parse(e.loc)
		if err != nil || !c.sameSite(u) || canonicalURL(u) == canonicalURL(c.listing) || !isJobURL(u) {
			continue
		}
		keep = append(keep, e)
	}
	under := func(e sitemapEntry) bool {
		u, _ := url.Parse(e.loc)
		return listingPath != "" && strings.HasPrefix(u.Path, listingPath+"/")
	}
	slices.SortStableFunc(keep, func(a, b sitemapEntry) int {
		if ua, ub := under(a), under(b); ua != ub {
			if ua {
				return -1
			}
			return 1
		}
		return b.lastmod.Compare(a.lastmod)
	})
	out := make([]string, len(keep))
	for i, e := range keep {
		out[i] = e.loc
	}
	return out, nil
}

func parseSitemap(body []byte) (children []string, urls []sitemapEntry, err error) {
	if len(body) > 2 && body[0] == 0x1f && body[1] == 0x8b {
		zr, err := gzip.NewReader(bytes.NewReader(body))
		if err != nil {
			return nil, nil, err
		}
		body, err = io.ReadAll(io.LimitReader(zr, genericMaxBody+1))
		if err != nil {
			return nil, nil, err
		}
		if len(body) > genericMaxBody {
			return nil, nil, fetch.ErrTooLarge
		}
	}
	dec := xml.NewDecoder(bytes.NewReader(body))
	dec.Strict = false
	var parent, field string
	var cur sitemapEntry
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return children, urls, nil
		}
		if err != nil {
			return children, urls, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "sitemap", "url":
				parent, cur = t.Name.Local, sitemapEntry{}
			case "loc", "lastmod":
				field = t.Name.Local
			}
		case xml.CharData:
			s := strings.TrimSpace(string(t))
			switch field {
			case "loc":
				cur.loc += s
			case "lastmod":
				if ts := ldTime(s, false); ts != nil {
					cur.lastmod = *ts
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "loc", "lastmod":
				field = ""
			case "sitemap":
				if cur.loc != "" {
					children = append(children, cur.loc)
				}
				parent = ""
			case "url":
				if cur.loc != "" && parent == "url" && len(urls) < genericMaxSitemapURLs {
					urls = append(urls, cur)
				}
				parent = ""
			}
		}
	}
}

var (
	jobWords     = regexp.MustCompile(`(?i)(job|career|vacanc|position|opening|opportunit|requisition|stellen|karriere|emploi|offres?-d|vacature|empleo|recruit|hiring|graduate|internship|\bintern\b|\binterns\b|apprentice|placement)`)
	sectionWords = map[string]bool{
		"search": true, "results": true, "faq": true, "faqs": true, "benefits": true, "about": true, "culture": true, "teams": true,
		"team": true, "departments": true, "locations": true, "location": true, "events": true, "students": true, "life": true,
		"blog": true, "news": true, "process": true, "how-we-hire": true, "login": true, "register": true, "profile": true,
		"alerts": true, "job-alerts": true, "saved": true, "privacy": true, "category": true, "categories": true, "tag": true,
		"page": true, "all": true, "apply": true, "values": true, "diversity": true, "stories": true, "people": true,
		"recommendations": true, "recommended": true, "saved-jobs": true, "my-applications": true,
	}
	adminWords = map[string]bool{"edit": true, "admin": true, "wp-admin": true, "preview": true, "login": true, "signin": true, "draft": true}
	infoWords  = map[string]bool{"about": true, "about-us": true, "who-we-are": true, "our-story": true, "culture": true,
		"life": true, "life-at": true, "benefits": true, "values": true, "stories": true, "people": true, "our-people": true,
		"blog": true, "news": true, "press": true, "events": true, "diversity": true, "inclusion": true, "teams": true,
		"team": true, "working-here": true, "why-join-us": true, "faq": true, "faqs": true}
	trailingWords = map[string]bool{"apply": true, "details": true, "view": true, "description": true}
	jobIDParams   = []string{"id", "jobid", "job_id", "jid", "gh_jid", "req", "reqid", "requisitionid", "posting", "postingid", "vacancy", "vacancyid", "job"}
	assetExt      = regexp.MustCompile(`(?i)\.(pdf|jpe?g|png|gif|svg|webp|css|js|xml|ico|zip|docx?|mp4)$`)
	hasDigit      = regexp.MustCompile(`\d`)
)

func isJobURL(u *url.URL) bool {
	if assetExt.MatchString(u.Path) {
		return false
	}
	q := u.Query()
	for _, k := range jobIDParams {
		if v := q.Get(k); v != "" && len(v) <= 64 && (hasDigit.MatchString(v) || len(v) >= 8) && jobWords.MatchString(u.Path+"?"+k) {
			return true
		}
	}
	segs := strings.FieldsFunc(strings.ToLower(u.Path), func(r rune) bool { return r == '/' })
	if slices.ContainsFunc(segs, func(s string) bool { return adminWords[s] || infoWords[s] }) {
		return false
	}
	last := len(segs) - 1
	if last > 0 && trailingWords[segs[last]] {
		last--
	}
	for i, s := range segs[:max(last, 0)] {
		if jobWords.MatchString(s) {
			return i < last && detailSegment(segs[last])
		}
	}
	return false
}

func detailSegment(s string) bool {
	if sectionWords[s] {
		return false
	}
	if hasDigit.MatchString(s) && len(s) >= 3 {
		return true
	}
	words := len(strings.FieldsFunc(s, func(r rune) bool { return r == '-' || r == '_' || r == '+' || r == '.' }))
	if jobWords.MatchString(s) {
		return words >= 3
	}
	return words >= 2
}

func jobScore(loc string) int {
	if jobWords.MatchString(loc) {
		return 1
	}
	return 0
}
