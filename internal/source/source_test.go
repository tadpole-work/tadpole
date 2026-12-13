package source

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"tadpole.work/tadpole/internal/fetch"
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
	for _, ats := range []string{"greenhouse", "lever", "ashby", "workday"} {
		if _, err := r.Get(ats); err != nil {
			t.Errorf("%s: %v", ats, err)
		}
	}
	if _, err := r.Get("smartrecruiters"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("smartrecruiters: want ErrUnsupported, got %v", err)
	}
}
