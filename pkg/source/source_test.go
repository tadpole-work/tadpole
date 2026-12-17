package source

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"tadpole.work/tadpole/pkg/fetch"
)

func fixtureServer(t *testing.T, file string) *httptest.Server {
	t.Helper()
	body, err := os.ReadFile("testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "missing") {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("User-Agent") != fetch.UserAgent {
			t.Errorf("User-Agent = %q", r.Header.Get("User-Agent"))
		}
		w.Header().Set("ETag", `W/"v1"`)
		if r.Header.Get("If-None-Match") == `W/"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestSources(t *testing.T) {
	c := fetch.New()
	cases := []struct {
		name      string
		file      string
		src       func(base string) Source
		wantTitle string
		wantLoc   string
	}{
		{"greenhouse", "greenhouse.json", func(b string) Source { return Greenhouse{Client: c, BaseURL: b} },
			"Campus AI Researcher, PhD/Postdoc (Intern)", "London"},
		{"lever", "lever.json", func(b string) Source { return Lever{Client: c, BaseURL: b} },
			"Forward Deployed Software Engineer, Internship - UK Government", "London, United Kingdom"},
		{"ashby", "ashby.json", func(b string) Source { return Ashby{Client: c, BaseURL: b} },
			"Intern Engineer", "London, United Kingdom"},
		{"workable", "workable.json", func(b string) Source { return Workable{Client: c, BaseURL: b} },
			"Account Executive", "London, England, United Kingdom"},
		{"recruitee", "recruitee.json", func(b string) Source { return Recruitee{Client: c, BaseURL: b} },
			"Finance AI & Automation Analyst", "Amsterdam, Noord-Holland, Netherlands"},
		{"teamtailor", "teamtailor.rss", func(b string) Source { return Teamtailor{Client: c, BaseURL: b} },
			"Senior Reward Partner", "Copenhagen, Denmark"},
		{"personio", "personio.xml", func(b string) Source { return Personio{Client: c, BaseURL: b} },
			"(Junior) Account Manager -  Small Business DACH (d/f/m)", "Munich"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := tc.src(fixtureServer(t, tc.file).URL)
			ctx := context.Background()

			res, err := src.Fetch(ctx, "acme", "")
			if err != nil || res.Status != StatusOK {
				t.Fatalf("fetch: status=%s err=%v", res.Status, err)
			}
			if res.ETag != `W/"v1"` || len(res.Raw) == 0 || len(res.Jobs) < 3 {
				t.Fatalf("etag=%q raw=%d jobs=%d", res.ETag, len(res.Raw), len(res.Jobs))
			}
			j := res.Jobs[0]
			if j.Title != tc.wantTitle || j.Locations[0] != tc.wantLoc {
				t.Errorf("first job = %q @ %q", j.Title, j.Locations[0])
			}
			for _, j := range res.Jobs {
				if j.ExternalID == "" || j.ApplyURL == "" || !strings.Contains(j.HTML, "<") || j.PostedAt == nil {
					t.Errorf("incomplete job %+v", j.ExternalID)
				}
				if strings.Contains(j.HTML, "&lt;p&gt;") {
					t.Errorf("%s: description still HTML-escaped", j.ExternalID)
				}
			}

			res, err = src.Fetch(ctx, "acme", `W/"v1"`)
			if err != nil || res.Status != StatusNotModified || res.ETag != `W/"v1"` {
				t.Fatalf("conditional: status=%s etag=%q err=%v", res.Status, res.ETag, err)
			}

			res, err = src.Fetch(ctx, "missing", "")
			if err != nil || res.Status != StatusNotFound {
				t.Fatalf("missing: status=%s err=%v", res.Status, err)
			}
		})
	}
}

func TestRegistry(t *testing.T) {
	r := NewRegistry(fetch.New(), nil, nil)
	for _, ats := range []string{"greenhouse", "lever", "ashby", "workday", "workable", "smartrecruiters", "teamtailor", "recruitee", "personio", "icims", "successfactors", "oracle", "apple", "amazon"} {
		if _, err := r.Get(ats); err != nil {
			t.Errorf("%s: %v", ats, err)
		}
	}
	if _, err := r.Get("taleo"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("taleo: want ErrUnsupported, got %v", err)
	}
}

func TestSmartRecruiters(t *testing.T) {
	list, err := os.ReadFile("testdata/smartrecruiters-list.json")
	if err != nil {
		t.Fatal(err)
	}
	detail, err := os.ReadFile("testdata/smartrecruiters-detail.json")
	if err != nil {
		t.Fatal(err)
	}
	var details int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/Experian/postings"):
			_, _ = w.Write(list)
		case strings.Contains(r.URL.Path, "/Experian/postings/"):
			details++
			_, _ = w.Write(detail)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	src := SmartRecruiters{Client: fetch.New(), BaseURL: srv.URL, WantDetail: func(title, _ string) bool { return !strings.Contains(title, "Executivo") }}
	res, err := src.Fetch(context.Background(), "Experian", "")
	if err != nil || res.Status != StatusOK || len(res.Jobs) != 3 {
		t.Fatalf("fetch: status=%s jobs=%d err=%v", res.Status, len(res.Jobs), err)
	}
	if details != 2 {
		t.Fatalf("detail requests = %d, want 2 (the third is declined by WantDetail)", details)
	}
	j := res.Jobs[0]
	if j.Title != "Assistente Comercial II (exclusiva pra PCD)" || j.Locations[0] != "São Paulo, BR" || j.WorkplaceHint != "hybrid" ||
		!strings.Contains(j.HTML, "<h3>") || !strings.HasPrefix(j.ApplyURL, "https://jobs.smartrecruiters.com/Experian/") || j.PostedAt == nil {
		t.Fatalf("first job: %+v", j)
	}
	if res.Jobs[2].HTML != "" || res.Jobs[2].ApplyURL == "" {
		t.Fatalf("a job without a detail fetch: %+v", res.Jobs[2])
	}
	if res, err := src.Fetch(context.Background(), "Missing", ""); err != nil || res.Status != StatusNotFound {
		t.Fatalf("missing: %s %v", res.Status, err)
	}
}

func TestSubdomainSlugsAreChecked(t *testing.T) {
	for _, src := range []Source{Recruitee{Client: fetch.New()}, Teamtailor{Client: fetch.New()}, Personio{Client: fetch.New()}} {
		if res, err := src.Fetch(context.Background(), "evil.com/x", ""); err == nil || res.Status != StatusError {
			t.Errorf("%T accepted a bad slug", src)
		}
	}
}

func TestPersonioFillsMissingDescriptionsFromEnglish(t *testing.T) {
	english, err := os.ReadFile("testdata/personio.xml")
	if err != nil {
		t.Fatal(err)
	}
	bare := regexp.MustCompile(`(?s)<jobDescriptions>.*?</jobDescriptions>`).ReplaceAll(english, []byte("<jobDescriptions></jobDescriptions>"))
	var englishCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("language") == "en" {
			englishCalls++
			_, _ = w.Write(english)
			return
		}
		_, _ = w.Write(bare)
	}))
	t.Cleanup(srv.Close)
	res, err := Personio{Client: fetch.New(), BaseURL: srv.URL}.Fetch(context.Background(), "acme", "")
	if err != nil || res.Status != StatusOK || englishCalls != 1 {
		t.Fatalf("status=%s english=%d err=%v", res.Status, englishCalls, err)
	}
	for _, j := range res.Jobs {
		if !strings.Contains(j.HTML, "<h3>") {
			t.Errorf("%s has no description", j.ExternalID)
		}
	}
}
