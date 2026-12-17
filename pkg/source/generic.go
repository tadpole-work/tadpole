package source

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"

	"tadpole.work/tadpole/pkg/fetch"
)

type Generic struct {
	Client     *fetch.Client
	Wait       func(ctx context.Context, host string) error
	WantDetail func(title, location string) bool
	MaxPages   int
	Now        func() time.Time
	Render     Renderer
}

type Renderer interface {
	Render(ctx context.Context, pageURL string) ([]byte, error)
}

const (
	GenericATS             = "generic"
	genericMaxPages        = 60
	genericMaxSitemaps     = 6
	genericMaxSitemapURLs  = 50_000
	genericMaxBody         = 8 << 20
	genericMaxFailureShare = 0.2
)

var (
	ErrRobotsDisallowed = errors.New("robots.txt disallows this page")
	ErrNotCareersURL    = errors.New("not an http(s) careers page URL")
	ErrNoRenderer       = errors.New("no JavaScript renderer configured")
)

func NewGeneric(wait func(ctx context.Context, host string) error, wantDetail func(title, location string) bool) Generic {
	c := fetch.NewPublic()
	c.MaxBody = genericMaxBody
	return Generic{Client: c, Wait: wait, WantDetail: wantDetail}
}

func (g Generic) Host() string { return GenericATS }

func (g Generic) BoardHost(slug string) string {
	if u, err := careersURL(slug); err == nil {
		return u.Hostname()
	}
	return GenericATS
}

func GenericBoard(page string) (string, error) {
	u, err := careersURL(page)
	if err != nil {
		return "", err
	}
	return canonicalURL(u), nil
}

func careersURL(slug string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(slug))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || !strings.Contains(u.Hostname(), ".") || u.User != nil {
		return nil, fmt.Errorf("%w: %q", ErrNotCareersURL, slug)
	}
	u.Fragment = ""
	return u, nil
}

type genericCrawl struct {
	g        Generic
	listing  *url.URL
	site     string
	robots   map[string]robotsRules
	fetched  int
	failed   int
	attempts int
	pages    []string
}

type genericRaw struct {
	Mode  string   `json:"mode"`
	Pages []string `json:"pages"`
	Jobs  []RawJob `json:"jobs"`
}

func (g Generic) Fetch(ctx context.Context, slug, _ string) (Result, error) {
	listing, err := careersURL(slug)
	if err != nil {
		return Result{Status: StatusNotFound}, err
	}
	c := &genericCrawl{g: g, listing: listing, site: siteOf(listing.Hostname())}
	if err := c.loadRobots(ctx); err != nil {
		return Result{Status: StatusError}, err
	}
	if !c.allowed(ctx, listing) {
		return Result{Status: StatusNotFound}, fmt.Errorf("%w: %s", ErrRobotsDisallowed, listing)
	}
	res, body, err := c.get(ctx, listing.String(), false)
	if err != nil || res.Status != StatusOK {
		return res, err
	}
	mode, jobs, base, err := c.structured(ctx, body)
	if err != nil {
		return Result{Status: StatusError}, err
	}
	if len(jobs) == 0 {
		mode = "sitemap"
		urls, err := c.sitemapJobURLs(ctx)
		if err != nil {
			return Result{Status: StatusError}, err
		}
		if jobs, err = c.details(ctx, urls, nil); err != nil {
			return Result{Status: StatusError}, err
		}
		if !slices.ContainsFunc(jobs, readJob) {
			jobs = nil
		}
	}
	if len(jobs) == 0 {
		mode = "html"
		if jobs, err = c.linked(ctx, body, base); err != nil {
			return Result{Status: StatusError}, err
		}
	}
	if !slices.ContainsFunc(jobs, readJob) && g.Render != nil {
		rmode, rjobs, err := c.rendered(ctx)
		switch {
		case err != nil && len(jobs) == 0:
			return Result{Status: StatusError}, err
		case slices.ContainsFunc(rjobs, readJob):
			mode, jobs = rmode, rjobs
		}
	}
	jobs = dedupJobs(jobs)
	raw, err := json.Marshal(genericRaw{Mode: mode, Pages: c.pages, Jobs: jobs})
	if err != nil {
		return Result{Status: StatusError}, err
	}
	return Result{Status: StatusOK, HTTPStatus: http.StatusOK, Raw: raw, Jobs: jobs}, nil
}

func readJob(j RawJob) bool { return !j.ListedOnly }

func (c *genericCrawl) structured(ctx context.Context, body []byte) (string, []RawJob, *url.URL, error) {
	doc := parseLD(body)
	base := baseURL(c.listing, doc)
	if jobs := c.postings(doc.postings, c.listing, c.listing, base, true); len(jobs) > 0 {
		return "jsonld", jobs, base, nil
	}
	if len(doc.itemURLs) == 0 {
		return "jsonld", nil, base, nil
	}
	jobs, err := c.details(ctx, resolveAll(base, doc.itemURLs), nil)
	return "itemlist", jobs, base, err
}

func (c *genericCrawl) linked(ctx context.Context, body []byte, base *url.URL) ([]RawJob, error) {
	links := jobLinks(body, base, c.site, c.listing)
	urls := make([]string, len(links))
	hints := map[string]jobLink{}
	for i, l := range links {
		urls[i] = l.URL
		hints[l.URL] = l
	}
	return c.details(ctx, c.prioritise(urls, hints), hints)
}

func (g Generic) RenderPage(ctx context.Context, page string) ([]byte, error) {
	if g.Render == nil {
		return nil, ErrNoRenderer
	}
	listing, err := careersURL(page)
	if err != nil {
		return nil, err
	}
	c := &genericCrawl{g: g, listing: listing, site: siteOf(listing.Hostname())}
	if err := c.loadRobots(ctx); err != nil {
		return nil, err
	}
	if !c.allowed(ctx, listing) {
		return nil, fmt.Errorf("%w: %s", ErrRobotsDisallowed, listing)
	}
	return c.render(ctx)
}

func (c *genericCrawl) render(ctx context.Context) ([]byte, error) {
	if c.g.Wait != nil {
		if err := c.g.Wait(ctx, c.listing.Hostname()); err != nil {
			return nil, err
		}
	}
	c.pages = append(c.pages, "render:"+c.listing.String())
	body, err := c.g.Render.Render(ctx, c.listing.String())
	if err != nil {
		return nil, fmt.Errorf("render %s: %w", c.listing, err)
	}
	return body, nil
}

func (c *genericCrawl) rendered(ctx context.Context) (string, []RawJob, error) {
	body, err := c.render(ctx)
	if err != nil {
		return "", nil, err
	}
	mode, jobs, base, err := c.structured(ctx, body)
	if err != nil || slices.ContainsFunc(jobs, readJob) {
		return "rendered-" + mode, jobs, err
	}
	jobs, err = c.linked(ctx, body, base)
	return "rendered-html", jobs, err
}

func (c *genericCrawl) now() time.Time {
	if c.g.Now != nil {
		return c.g.Now()
	}
	return time.Now()
}

func (c *genericCrawl) maxPages() int {
	if c.g.MaxPages > 0 {
		return c.g.MaxPages
	}
	return genericMaxPages
}

func (c *genericCrawl) get(ctx context.Context, u string, text bool) (Result, []byte, error) {
	if c.g.Wait != nil {
		if err := c.g.Wait(ctx, hostOf(u)); err != nil {
			return Result{Status: StatusError}, nil, err
		}
	}
	c.pages = append(c.pages, u)
	var res fetch.Response
	var err error
	if text {
		res, err = c.g.Client.GetText(ctx, u)
	} else {
		res, err = c.g.Client.GetPage(ctx, u)
	}
	if err != nil {
		return Result{Status: StatusError, HTTPStatus: res.Status}, nil, err
	}
	out := Result{HTTPStatus: res.Status}
	switch res.Status {
	case http.StatusOK:
		out.Status = StatusOK
		return out, res.Body, nil
	case http.StatusNotFound, http.StatusGone:
		out.Status = StatusNotFound
		return out, nil, nil
	default:
		out.Status, out.RetryAfter = StatusError, res.RetryAfter
		return out, nil, fmt.Errorf("%s answered HTTP %d", hostOf(u), res.Status)
	}
}

func (c *genericCrawl) details(ctx context.Context, urls []string, hints map[string]jobLink) ([]RawJob, error) {
	var jobs []RawJob
	seen := map[string]bool{}
	var pick map[int]bool
	if hints == nil {
		pick = c.pickPages(len(urls))
	}
	for i, u := range urls {
		pu, err := url.Parse(u)
		if err != nil || seen[pu.String()] || !c.sameSite(pu) {
			continue
		}
		seen[pu.String()] = true
		h, hinted := hints[u]
		hinted = hinted && h.usable()
		if pick != nil && !pick[i] {
			jobs = append(jobs, RawJob{ExternalID: GenericExternalID(canonicalURL(pu)), ApplyURL: pu.String(), ListedOnly: true})
			continue
		}
		if c.fetched >= c.maxPages() || !c.allowed(ctx, pu) {
			if hinted {
				jobs = append(jobs, h.rawJob(pu, nil))
			}
			continue
		}
		c.fetched++
		c.attempts++
		res, body, err := c.get(ctx, pu.String(), false)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			if errors.Is(err, fetch.ErrChallenged) {
				return nil, err
			}
			c.failed++
			if hinted {
				jobs = append(jobs, h.rawJob(pu, nil))
			} else {
				jobs = append(jobs, RawJob{ExternalID: GenericExternalID(canonicalURL(pu)), ApplyURL: pu.String(), ListedOnly: true})
			}
			continue
		}
		if res.Status == StatusNotFound {
			continue
		}
		doc := parseLD(body)
		page := c.canonicalOf(pu, doc)
		onePage := len(doc.postings) == 1
		if found := c.postings(doc.postings, page, pu, baseURL(pu, doc), !onePage); len(found) > 0 {
			jobs = append(jobs, found...)
			continue
		}
		if _, ok := hints[u]; ok {
			if j := h.rawJob(page, body); j.Title != "" {
				jobs = append(jobs, j)
			}
		}
	}
	if c.attempts > 0 && float64(c.failed) > genericMaxFailureShare*float64(c.attempts) {
		return nil, fmt.Errorf("%d of %d job pages on %s failed to load", c.failed, c.attempts, c.listing.Hostname())
	}
	return jobs, nil
}

func (c *genericCrawl) pickPages(n int) map[int]bool {
	budget := c.maxPages() - c.fetched
	if n <= budget {
		return nil
	}
	pick := map[int]bool{}
	newest := max(budget/2, 0)
	for i := range newest {
		pick[i] = true
	}
	rest, window := n-newest, budget-newest
	start := int(c.now().Unix()/3600) * window % rest
	for i := range window {
		pick[newest+(start+i)%rest] = true
	}
	return pick
}

func (c *genericCrawl) prioritise(urls []string, hints map[string]jobLink) []string {
	if c.g.WantDetail == nil {
		return urls
	}
	out := slices.Clone(urls)
	slices.SortStableFunc(out, func(a, b string) int {
		wa, wb := c.g.WantDetail(hints[a].Title, hints[a].Location), c.g.WantDetail(hints[b].Title, hints[b].Location)
		switch {
		case wa && !wb:
			return -1
		case wb && !wa:
			return 1
		}
		return 0
	})
	return out
}

func (c *genericCrawl) sameSite(u *url.URL) bool {
	return (u.Scheme == "https" || u.Scheme == "http") && siteOf(u.Hostname()) == c.site
}

func siteOf(host string) string {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if net.ParseIP(host) != nil {
		return host
	}
	if site, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil {
		return site
	}
	return host
}

func canonicalURL(u *url.URL) string {
	c := *u
	c.Fragment, c.RawFragment = "", ""
	c.Host = strings.ToLower(c.Host)
	c.Scheme = strings.ToLower(c.Scheme)
	c.Host = strings.TrimSuffix(strings.TrimSuffix(c.Host, ":443"), ":80")
	if q := c.Query(); len(q) > 0 {
		for k := range q {
			lk := strings.ToLower(k)
			if strings.HasPrefix(lk, "utm_") || lk == "gclid" || lk == "fbclid" || lk == "src" || lk == "source" || lk == "ref" {
				q.Del(k)
			}
		}
		c.RawQuery = q.Encode()
	}
	if len(c.Path) > 1 {
		c.Path = strings.TrimSuffix(c.Path, "/")
		c.RawPath = ""
	}
	return c.String()
}

func GenericExternalID(canonical string, extra ...string) string {
	parts := append([]string{canonical}, extra...)
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return "g_" + hex.EncodeToString(sum[:12])
}

func resolveAll(base *url.URL, refs []string) []string {
	var out []string
	for _, r := range refs {
		if u, err := base.Parse(strings.TrimSpace(r)); err == nil {
			out = append(out, u.String())
		}
	}
	return out
}

func dedupJobs(jobs []RawJob) []RawJob {
	seen := map[string]bool{}
	out := jobs[:0]
	for _, j := range jobs {
		if seen[j.ExternalID] {
			continue
		}
		seen[j.ExternalID] = true
		out = append(out, j)
	}
	return out
}
