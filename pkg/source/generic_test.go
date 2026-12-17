package source

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"tadpole.work/tadpole/pkg/fetch"
)

type siteFixture struct {
	t     *testing.T
	srv   *httptest.Server
	mu    sync.Mutex
	files map[string]string
	hits  []string
}

func newSite(t *testing.T, files map[string]string) *siteFixture {
	t.Helper()
	s := &siteFixture{t: t, files: files}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != fetch.UserAgent {
			t.Errorf("User-Agent = %q", r.Header.Get("User-Agent"))
		}
		s.mu.Lock()
		s.hits = append(s.hits, r.URL.RequestURI())
		file, ok := s.files[r.URL.RequestURI()]
		s.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		body, err := os.ReadFile("testdata/generic/" + file)
		if err != nil {
			t.Error(err)
		}
		_, _ = w.Write([]byte(strings.ReplaceAll(string(body), "{{base}}", s.srv.URL)))
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *siteFixture) set(path, file string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if file == "" {
		delete(s.files, path)
		return
	}
	s.files[path] = file
}

func (s *siteFixture) fetched(path string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Contains(s.hits, path)
}

func (s *siteFixture) generic() Generic {
	var waits []string
	return Generic{
		Client: &fetch.Client{HTTP: s.srv.Client(), Backoff: time.Millisecond, MaxBody: 1 << 20},
		Wait:   func(_ context.Context, host string) error { waits = append(waits, host); return nil },
		Now:    func() time.Time { return time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC) },
	}
}

func byTitle(t *testing.T, jobs []RawJob) map[string]RawJob {
	t.Helper()
	out := map[string]RawJob{}
	for _, j := range jobs {
		if _, dup := out[j.Title]; dup {
			t.Errorf("duplicate job %q", j.Title)
		}
		out[j.Title] = j
	}
	return out
}

func TestGenericListingJSONLD(t *testing.T) {
	site := newSite(t, map[string]string{"/careers": "listing-jsonld.html", "/careers/": "listing-jsonld.html"})
	res, err := site.generic().Fetch(context.Background(), site.srv.URL+"/careers", "")
	if err != nil || res.Status != StatusOK {
		t.Fatalf("Fetch = %v, %v", res.Status, err)
	}
	jobs := byTitle(t, res.Jobs)
	if len(jobs) != 2 {
		t.Fatalf("jobs = %v, want the intern and the analyst (the expired one dropped)", jobs)
	}
	intern := jobs["Software Engineering Intern"]
	if want := site.srv.URL + "/careers/jobs/123-software-engineering-intern"; intern.ApplyURL != want {
		t.Errorf("ApplyURL = %q, want %q (relative url resolved, utm_ stripped)", intern.ApplyURL, want)
	}
	if intern.ExternalID != GenericExternalID(intern.ApplyURL) {
		t.Errorf("ExternalID = %q, want the canonical URL hash", intern.ExternalID)
	}
	if !slices.Equal(intern.Locations, []string{"London, England, GB"}) || intern.Country != "GB" {
		t.Errorf("location = %v / %q", intern.Locations, intern.Country)
	}
	if intern.SalaryText != "GBP 30000 - GBP 35000 per year" {
		t.Errorf("SalaryText = %q", intern.SalaryText)
	}
	if intern.PostedAt == nil || intern.PostedAt.Format(time.DateOnly) != "2026-11-01" || intern.Deadline == nil || intern.Deadline.Year() != 2099 {
		t.Errorf("dates = %v / %v", intern.PostedAt, intern.Deadline)
	}
	if !strings.Contains(intern.HTML, "<strong>payments</strong>") || !strings.Contains(intern.HTML, "intern, full time") {
		t.Errorf("HTML = %q, want unescaped description and employment type", intern.HTML)
	}
	if intern.Heuristic {
		t.Error("JSON-LD job marked heuristic")
	}
	analyst := jobs["Graduate Data Analyst"]
	if analyst.WorkplaceHint != "remote" || !slices.Equal(analyst.Locations, []string{"Remote - United Kingdom"}) {
		t.Errorf("remote job = %q %v", analyst.WorkplaceHint, analyst.Locations)
	}
	if analyst.ApplyURL != site.srv.URL+"/careers" || analyst.ExternalID != GenericExternalID(site.srv.URL+"/careers", "B-7") {
		t.Errorf("posting without url = %q %q", analyst.ApplyURL, analyst.ExternalID)
	}
	again, err := site.generic().Fetch(context.Background(), site.srv.URL+"/careers/", "")
	if err != nil || len(again.Jobs) != 2 || byTitle(t, again.Jobs)["Graduate Data Analyst"].ExternalID != analyst.ExternalID {
		t.Errorf("IDs not stable across runs: %v %v", again.Jobs, err)
	}
	if !strings.Contains(string(res.Raw), `"mode":"jsonld"`) {
		t.Errorf("Raw = %s", res.Raw)
	}
}

func TestGenericGraphAndItemList(t *testing.T) {
	site := newSite(t, map[string]string{"/careers": "listing-graph.html"})
	res, err := site.generic().Fetch(context.Background(), site.srv.URL+"/careers", "")
	if err != nil {
		t.Fatal(err)
	}
	jobs := byTitle(t, res.Jobs)
	week, placement := jobs["Summer Insight Week"], jobs["Year in Industry Placement"]
	if !slices.Equal(week.Locations, []string{"Leeds, United Kingdom", "Bristol"}) {
		t.Errorf("week locations = %v", week.Locations)
	}
	if placement.ApplyURL != "https://acme.example/careers/jobs/402-placement" ||
		!slices.Equal(placement.Locations, []string{"Edinburgh, United Kingdom"}) {
		t.Errorf("placement = %+v", placement)
	}
}

func TestGenericSitemaps(t *testing.T) {
	site := newSite(t, map[string]string{
		"/careers":                             "listing-plain.html",
		"/robots.txt":                          "robots-sitemap.txt",
		"/sitemap_index.xml":                   "sitemap_index.xml",
		"/sitemap-pages.xml":                   "sitemap-pages.xml",
		"/sitemap-jobs.xml":                    "sitemap-jobs.xml",
		"/careers/jobs/101-graduate-analyst":   "job-101.html",
		"/careers/jobs/102-data-intern":        "job-102.html",
		"/careers/jobs/secret-role-99":         "job-101.html",
		"/careers/jobs/999-never-in-a-sitemap": "job-101.html",
	})
	res, err := site.generic().Fetch(context.Background(), site.srv.URL+"/careers", "")
	if err != nil || res.Status != StatusOK {
		t.Fatalf("Fetch = %v, %v", res.Status, err)
	}
	jobs := byTitle(t, res.Jobs)
	if len(jobs) != 2 {
		t.Fatalf("jobs = %v", jobs)
	}
	if site.fetched("/careers/jobs/secret-role-99") {
		t.Error("fetched a page robots.txt disallows")
	}
	analyst := jobs["Graduate Analyst"]
	if analyst.ApplyURL != site.srv.URL+"/careers/jobs/101-graduate-analyst" || analyst.ExternalID != GenericExternalID(analyst.ApplyURL) {
		t.Errorf("analyst = %+v", analyst)
	}
	intern := jobs["Data Intern"]
	if intern.ApplyURL != site.srv.URL+"/careers/jobs/102-data-intern" {
		t.Errorf("a canonical link to the listing must not replace the job URL: %q", intern.ApplyURL)
	}
	if intern.WorkplaceHint != "remote" {
		t.Errorf("TELECOMMUTE → %q", intern.WorkplaceHint)
	}
	if !strings.Contains(string(res.Raw), `"mode":"sitemap"`) {
		t.Errorf("Raw = %s", res.Raw)
	}
}

func TestGenericSitemapPageBudget(t *testing.T) {
	site := newSite(t, map[string]string{
		"/careers":                           "listing-plain.html",
		"/robots.txt":                        "robots-sitemap.txt",
		"/sitemap_index.xml":                 "sitemap_index.xml",
		"/sitemap-pages.xml":                 "sitemap-pages.xml",
		"/sitemap-jobs.xml":                  "sitemap-jobs.xml",
		"/careers/jobs/101-graduate-analyst": "job-101.html",
		"/careers/jobs/102-data-intern":      "job-102.html",
	})
	g := site.generic()
	g.MaxPages = 1
	res, err := g.Fetch(context.Background(), site.srv.URL+"/careers", "")
	if err != nil {
		t.Fatal(err)
	}
	var read, listed int
	ids := map[string]bool{}
	for _, j := range res.Jobs {
		ids[j.ExternalID] = true
		if j.ListedOnly {
			listed++
		} else {
			read++
		}
	}
	if read != 1 || listed != 3 {
		t.Errorf("read %d, listed only %d; want 1 read and the other three sitemap entries listed", read, listed)
	}
	for _, p := range []string{"/careers/jobs/101-graduate-analyst", "/careers/jobs/102-data-intern"} {
		if !ids[GenericExternalID(site.srv.URL+p)] {
			t.Errorf("%s not listed: a job past the page cap would be closed", p)
		}
	}
}

func TestGenericRobotsDisallowsListing(t *testing.T) {
	site := newSite(t, map[string]string{"/robots.txt": "robots-sitemap.txt", "/careers/jobs/secret": "listing-jsonld.html"})
	res, err := site.generic().Fetch(context.Background(), site.srv.URL+"/careers/jobs/secret", "")
	if !errors.Is(err, ErrRobotsDisallowed) || res.Status != StatusNotFound {
		t.Fatalf("Fetch = %v, %v; want robots refusal", res.Status, err)
	}
	if site.fetched("/careers/jobs/secret") {
		t.Error("fetched the disallowed page")
	}
}

func TestGenericHTMLFallback(t *testing.T) {
	site := newSite(t, map[string]string{
		"/careers":                             "listing-html.html",
		"/careers/jobs/201-marketing-intern":   "job-201.html",
		"/careers/jobs/202-sales-graduate":     "job-202.html",
		"/careers/jobs/203-operations-analyst": "job-203.html",
	})
	res, err := site.generic().Fetch(context.Background(), site.srv.URL+"/careers", "")
	if err != nil {
		t.Fatal(err)
	}
	jobs := byTitle(t, res.Jobs)
	if len(jobs) != 3 {
		t.Fatalf("jobs = %+v, want marketing, sales and operations only", res.Jobs)
	}
	marketing := jobs["Marketing Intern"]
	if !marketing.Heuristic || !slices.Equal(marketing.Locations, []string{"Manchester, UK"}) ||
		marketing.ApplyURL != site.srv.URL+"/careers/jobs/201-marketing-intern" {
		t.Errorf("marketing = %+v", marketing)
	}
	sales := jobs["Sales Graduate Scheme 2027"]
	if sales.Heuristic || sales.WorkplaceHint != "remote" {
		t.Errorf("a job page with JSON-LD should upgrade the link: %+v", sales)
	}
	ops := jobs["Operations Analyst"]
	if !ops.Heuristic || !slices.Equal(ops.Locations, []string{"Glasgow, Scotland"}) {
		t.Errorf("ops = %+v", ops)
	}
	for _, path := range []string{"/careers/jobs/999-nav-promo-role", "/careers/jobs/888-footer-role", "/careers/jobs/666-script-role"} {
		if site.fetched(path) {
			t.Errorf("followed %s", path)
		}
	}
}

func TestGenericPageCapKeepsLinkedJobs(t *testing.T) {
	site := newSite(t, map[string]string{"/careers": "listing-html.html", "/careers/jobs/201-marketing-intern": "job-201.html"})
	g := site.generic()
	g.MaxPages = 1
	res, err := g.Fetch(context.Background(), site.srv.URL+"/careers", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Jobs) != 3 {
		t.Errorf("jobs past the page cap must still be listed from their links, or they would be closed: %+v", res.Jobs)
	}
}

func TestGenericClosedPosting(t *testing.T) {
	site := newSite(t, map[string]string{"/careers": "listing-jsonld.html"})
	first, err := site.generic().Fetch(context.Background(), site.srv.URL+"/careers", "")
	if err != nil {
		t.Fatal(err)
	}
	site.set("/careers", "listing-graph.html")
	second, err := site.generic().Fetch(context.Background(), site.srv.URL+"/careers", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, j := range first.Jobs {
		if slices.ContainsFunc(second.Jobs, func(k RawJob) bool { return k.ExternalID == j.ExternalID }) {
			t.Errorf("%q still listed after it left the page", j.Title)
		}
	}
	site.set("/careers", "")
	gone, err := site.generic().Fetch(context.Background(), site.srv.URL+"/careers", "")
	if gone.Status != StatusNotFound || err != nil {
		t.Errorf("removed careers page = %v, %v", gone.Status, err)
	}
}

func TestGenericLimitsAndErrors(t *testing.T) {
	site := newSite(t, map[string]string{"/careers": "listing-jsonld.html"})
	g := site.generic()
	g.Client.MaxBody = 100
	if _, err := g.Fetch(context.Background(), site.srv.URL+"/careers", ""); !errors.Is(err, fetch.ErrTooLarge) {
		t.Errorf("oversized page: err = %v", err)
	}
	for _, slug := range []string{"", "acme", "ftp://acme.example/careers", "https://user:pw@acme.example/careers", "https://localhost/careers"} {
		if res, err := site.generic().Fetch(context.Background(), slug, ""); res.Status != StatusNotFound || !errors.Is(err, ErrNotCareersURL) {
			t.Errorf("Fetch(%q) = %v, %v", slug, res.Status, err)
		}
	}
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		t.Errorf("fetched %s while robots.txt was failing", r.URL.Path)
	}))
	defer broken.Close()
	g = Generic{Client: &fetch.Client{HTTP: broken.Client(), Backoff: time.Millisecond}}
	if res, err := g.Fetch(context.Background(), broken.URL+"/careers", ""); err == nil || res.Status != StatusError {
		t.Errorf("robots 5xx = %v, %v; want an error", res.Status, err)
	}
}

func TestParseRobots(t *testing.T) {
	r := parseRobots([]byte("User-agent: *\nDisallow: /private\nAllow: /private/ok$\nDisallow: /*.pdf$\n\nUser-agent: other\nDisallow: /\nSitemap: https://x.example/s.xml\n"))
	cases := map[string]bool{
		"/": true, "/private": false, "/private/x": false, "/private/ok": true, "/private/ok/more": false,
		"/files/a.pdf": false, "/files/a.pdf?x=1": true, "/robots.txt": true,
	}
	for p, want := range cases {
		u, _ := url.Parse("https://x.example" + p)
		if got := r.allowed(u); got != want {
			t.Errorf("allowed(%s) = %v, want %v", p, got, want)
		}
	}
	if !slices.Equal(r.sitemaps, []string{"https://x.example/s.xml"}) {
		t.Errorf("sitemaps = %v", r.sitemaps)
	}
	own := parseRobots([]byte("User-agent: *\nDisallow: /\n\nUser-agent: tadpole-bot\nDisallow: /admin\n"))
	if u, _ := url.Parse("https://x.example/careers"); !own.allowed(u) {
		t.Error("a group naming tadpole-bot should replace the * group")
	}
}

func TestIsJobURL(t *testing.T) {
	cases := map[string]bool{
		"/careers/jobs/123-software-engineer":                      true,
		"/jobs/graduate-software-engineer-london":                  true,
		"/careers/job?id=48213":                                    true,
		"/careers/apply?gh_jid=4567890":                            true,
		"/en/karriere/stellenangebote/werkstudent-marketing-m-w-d": true,
		"/careers":                        false,
		"/careers/jobs":                   false,
		"/careers/benefits":               false,
		"/careers/jobs/search":            false,
		"/careers/early-careers":          false,
		"/about/team/jane-doe-smith":      false,
		"/careers/jobs/brochure-2026.pdf": false,
		"/international/news/new-office":  false,
	}
	for p, want := range cases {
		u, _ := url.Parse("https://acme.example" + p)
		if got := isJobURL(u); got != want {
			t.Errorf("isJobURL(%s) = %v, want %v", p, got, want)
		}
	}
}

func TestSiteOf(t *testing.T) {
	if siteOf("careers.acme.co.uk") != "acme.co.uk" || siteOf("www.acme.co.uk") != "acme.co.uk" || siteOf("127.0.0.1") != "127.0.0.1" {
		t.Error("siteOf")
	}
}

func TestJobLinksTitles(t *testing.T) {
	page := `<main><ul>
<li><a href="/jobs/results/123-finance-placement">Learn more about Finance Placement</a><span class="location">Leeds</span></li>
<li><h3>Audit Graduate</h3><a href="/jobs/results/124-audit-graduate">Apply now</a></li>
<li><a href="/jobs/recommendations">Recommended jobs</a></li>
</ul></main>`
	base, _ := url.Parse("https://careers.acme.example/jobs")
	got := jobLinks([]byte(page), base, "acme.example", base)
	if len(got) != 2 || got[0].Title != "Finance Placement" || got[0].Location != "Leeds" || got[1].Title != "Audit Graduate" {
		t.Errorf("jobLinks = %+v", got)
	}
}

type fakeRenderer struct {
	file  string
	err   error
	calls *[]string
}

func (f fakeRenderer) Render(_ context.Context, pageURL string) ([]byte, error) {
	*f.calls = append(*f.calls, pageURL)
	if f.err != nil {
		return nil, f.err
	}
	return os.ReadFile("testdata/generic/" + f.file)
}

func TestGenericRendersOnlyWhenStaticFindsNothing(t *testing.T) {
	ctx := context.Background()
	site := newSite(t, map[string]string{"/careers": "listing-plain.html"})
	var calls []string
	g := site.generic()
	g.Render = fakeRenderer{file: "listing-jsonld.html", calls: &calls}
	res, err := g.Fetch(ctx, site.srv.URL+"/careers", "")
	if err != nil || res.Status != StatusOK || len(res.Jobs) == 0 {
		t.Fatalf("rendered: %+v, %v", res, err)
	}
	if len(calls) != 1 || calls[0] != site.srv.URL+"/careers" || !strings.Contains(string(res.Raw), `"mode":"rendered-jsonld"`) {
		t.Fatalf("render calls %v, raw %s", calls, res.Raw)
	}
	if _, ok := byTitle(t, res.Jobs)["Software Engineering Intern"]; !ok {
		t.Errorf("jobs = %+v", res.Jobs)
	}

	calls = nil
	site.set("/careers", "listing-jsonld.html")
	if res, err := g.Fetch(ctx, site.srv.URL+"/careers", ""); err != nil || len(res.Jobs) == 0 || len(calls) != 0 {
		t.Fatalf("static jobs must not render: %d jobs, %v, calls %v", len(res.Jobs), err, calls)
	}

	site.set("/careers", "listing-plain.html")
	g.Render = fakeRenderer{err: errors.New("chrome unreachable"), calls: &calls}
	if res, err := g.Fetch(ctx, site.srv.URL+"/careers", ""); err == nil || res.Status != StatusError || !strings.Contains(err.Error(), "chrome unreachable") {
		t.Fatalf("a failed render with nothing static should fail the crawl: %+v, %v", res, err)
	}

	site.set("/robots.txt", "robots-sitemap.txt")
	calls = nil
	if _, err := g.Fetch(ctx, site.srv.URL+"/careers/jobs/secret", ""); !errors.Is(err, ErrRobotsDisallowed) || len(calls) != 0 {
		t.Fatalf("robots.txt must stop rendering too: %v, calls %v", err, calls)
	}
}
