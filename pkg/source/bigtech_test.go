package source

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"tadpole.work/tadpole/pkg/fetch"
)

func TestApple(t *testing.T) {
	srv, hits := routes(t, func(r *http.Request) string {
		switch {
		case r.URL.Path == "/en-us/search" && r.URL.Query().Get("team") == appleStudentTeamParam:
			return "apple-search-students.html"
		case r.URL.Path == "/en-us/search" && r.URL.Query().Get("sort") == "newest":
			return "apple-search.html"
		case r.URL.Path == "/en-us/details/200698170-4170/machine-learning-engineer-intern-speech":
			return "apple-detail.html"
		}
		return ""
	})
	src := Apple{Client: fetch.New(), BaseURL: srv.URL, WantDetail: func(title, _ string) bool { return strings.Contains(title, "Intern") }}
	res, err := src.Fetch(context.Background(), AppleBoard, "")
	if err != nil || res.Status != StatusOK {
		t.Fatalf("Fetch: %v, %+v", err, res)
	}
	if len(res.Jobs) != 2 {
		t.Fatalf("got %d jobs, want 2 (the intern listed twice counts once): %+v", len(res.Jobs), res.Jobs)
	}
	intern, senior := res.Jobs[0], res.Jobs[1]
	if intern.ExternalID != "200698170-4170" || intern.ApplyURL != "https://jobs.apple.com/en-us/details/200698170-4170/machine-learning-engineer-intern-speech" ||
		intern.PostedAt == nil || intern.PostedAt.Format("2006-01-02") != "2026-12-16" || !slices.Equal(intern.Locations, []string{"Zurich, Switzerland"}) {
		t.Errorf("intern = %+v", intern)
	}
	if !strings.Contains(intern.HTML, "<h3>Minimum qualifications</h3><p>Bachelor&#39;s degree in CS</p><p>PyTorch</p>") || !strings.Contains(intern.HTML, "<p>Join the Siri team.</p>") {
		t.Errorf("intern HTML = %q", intern.HTML)
	}
	if senior.WorkplaceHint != "remote" || senior.HTML != "<p>Build Maps.</p>" || !slices.Equal(senior.Locations, []string{"United Kingdom"}) {
		t.Errorf("senior = %+v", senior)
	}
	details := 0
	for _, h := range *hits {
		if strings.Contains(h, "/details/") {
			details++
		}
	}
	if details != 1 {
		t.Errorf("fetched %d detail pages, want only the intern's: %v", details, *hits)
	}
	if res, err := src.Fetch(context.Background(), "google", ""); err != nil || res.Status != StatusNotFound {
		t.Errorf("unknown board: %+v, %v", res, err)
	}
}

func TestAppleHydration(t *testing.T) {
	if _, err := parseAppleHydration([]byte("<html>no data</html>")); err == nil {
		t.Error("a page without hydration data should fail")
	}
	if _, err := parseAppleHydration([]byte(`window.__staticRouterHydrationData = JSON.parse("{\"loaderData`)); err == nil {
		t.Error("a cut-off string should fail")
	}
	d, err := parseAppleHydration([]byte(`x window.__staticRouterHydrationData = JSON.parse("{\"loaderData\":{\"search\":{\"totalRecords\":3,\"searchResults\":[{\"id\":\"a\\\"b\"}]}}}"); y`))
	if err != nil || d.LoaderData.Search == nil || d.LoaderData.Search.TotalRecords != 3 || d.LoaderData.Search.Results[0].ID != `a"b` {
		t.Fatalf("parse: %+v, %v", d, err)
	}
}

func TestAmazon(t *testing.T) {
	srv, hits := routes(t, func(r *http.Request) string {
		if r.URL.Path != "/en/search.json" || r.URL.Query().Get("result_limit") != "100" || r.URL.Query().Get("sort") != "recent" {
			return ""
		}
		if r.URL.Query().Get("business_category[]") == amazonStudentProgram {
			return "amazon-students.json"
		}
		return "amazon-recent.json"
	})
	res, err := Amazon{Client: fetch.New(), BaseURL: srv.URL}.Fetch(context.Background(), AmazonBoard, "")
	if err != nil || res.Status != StatusOK {
		t.Fatalf("Fetch: %v, %+v", err, res)
	}
	if len(*hits) != 2 || len(res.Jobs) != 2 {
		t.Fatalf("got %d jobs from %v", len(res.Jobs), *hits)
	}
	intern, pm := res.Jobs[0], res.Jobs[1]
	if intern.ExternalID != "10629362" || intern.ApplyURL != "https://www.amazon.jobs/en/jobs/10629362/2027-software-dev-engineer-intern-edinburgh" ||
		intern.Country != "GB" || intern.WorkplaceHint != "onsite" || !slices.Equal(intern.Locations, []string{"Edinburgh, United Kingdom"}) ||
		intern.PostedAt == nil || intern.PostedAt.Format("2006-01-02") != "2026-12-15" || !strings.Contains(intern.HTML, "<h3>Basic qualifications</h3>") {
		t.Errorf("intern = %+v", intern)
	}
	if pm.WorkplaceHint != "hybrid" || pm.Country != "US" || !strings.Contains(pm.HTML, "<h3>Preferred qualifications</h3><p>- MBA</p>") {
		t.Errorf("pm = %+v", pm)
	}
	if res, err := (Amazon{Client: fetch.New(), BaseURL: srv.URL}).Fetch(context.Background(), "aws", ""); err != nil || res.Status != StatusNotFound {
		t.Errorf("unknown board: %+v, %v", res, err)
	}
}

func TestOwners(t *testing.T) {
	srv, _ := routes(t, func(r *http.Request) string {
		switch r.URL.Path {
		case "/v1/boards/stripe", "/v1/boards/nopage":
			return "owner-greenhouse.json"
		case "/api/v1/accounts/commonai":
			return "owner-workable.json"
		case "/gs/api/offers/":
			return "recruitee.json"
		case "/palantir", "/acme/":
			return "owner-page.html"
		case "/stripe":
			return "owner-greenhouse-page.html"
		case "/3e":
			return "owner-ashby.html"
		}
		return ""
	})
	ctx := context.Background()
	c := fetch.New()
	cases := []struct {
		src  OwnerFinder
		slug string
		name string
		host string
		site string
	}{
		{Greenhouse{Client: c, BaseURL: srv.URL}, "stripe", "Stripe", "stripe.com", "stripe.com"},
		{Ashby{Client: c, BaseURL: srv.URL}, "3e", "3E", "www.3eco.com", "www.3eco.com"},
		{Workable{Client: c, BaseURL: srv.URL}, "commonai", "CommonAI C.I.C.", "commonai.org", ""},
		{Lever{Client: c, BaseURL: srv.URL}, "palantir", "Palantir Technologies", "www.palantir.com", ""},
		{Teamtailor{Client: c, BaseURL: srv.URL}, "acme", "Palantir Technologies", "www.palantir.com", ""},
		{Personio{Client: c, BaseURL: srv.URL}, "acme", "Palantir Technologies", "www.palantir.com", ""},
	}
	for _, tc := range cases {
		o, err := tc.src.Owner(ctx, tc.slug)
		if err != nil || o.Name != tc.name || o.Site != tc.site || !slices.Contains(o.Hosts, tc.host) {
			t.Errorf("%T.Owner(%q) = %+v, %v", tc.src, tc.slug, o, err)
		}
	}
	o, err := Recruitee{Client: c, BaseURL: srv.URL}.Owner(ctx, "gs")
	if err != nil || len(o.Hosts) == 0 {
		t.Errorf("recruitee owner = %+v, %v", o, err)
	}
	if o, err := (Greenhouse{Client: c, BaseURL: srv.URL}).Owner(ctx, "nopage"); err != nil || o.Name != "Stripe" || o.Site != "" {
		t.Errorf("a missing board page should leave the site empty: %+v, %v", o, err)
	}
	if _, err := (Ashby{Client: c, BaseURL: srv.URL}).Owner(ctx, "missing"); err == nil {
		t.Error("a missing board page should fail")
	}
}

func TestBigTechCount(t *testing.T) {
	srv, hits := routes(t, func(r *http.Request) string {
		switch r.URL.Path {
		case "/en-us/search":
			return "apple-search.html"
		case "/en/search.json":
			return "amazon-recent.json"
		}
		return ""
	})
	ctx := context.Background()
	if n, err := (Apple{Client: fetch.New(), BaseURL: srv.URL}).Count(ctx, AppleBoard); err != nil || n != 2 {
		t.Errorf("apple count = %d, %v", n, err)
	}
	if n, err := (Amazon{Client: fetch.New(), BaseURL: srv.URL}).Count(ctx, AmazonBoard); err != nil || n != 2 {
		t.Errorf("amazon count = %d, %v", n, err)
	}
	if n, err := (Amazon{Client: fetch.New(), BaseURL: srv.URL}).Count(ctx, "aws"); err != nil || n != 0 {
		t.Errorf("unknown board count = %d, %v", n, err)
	}
	if len(*hits) != 2 {
		t.Errorf("counting should cost one request per board: %v", *hits)
	}
}
