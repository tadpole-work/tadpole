package source

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"tadpole.work/tadpole/pkg/fetch"
)

func routes(t *testing.T, route func(r *http.Request) string) (*httptest.Server, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var hits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != fetch.UserAgent {
			t.Errorf("User-Agent = %q", r.Header.Get("User-Agent"))
		}
		mu.Lock()
		hits = append(hits, r.URL.String())
		mu.Unlock()
		file := route(r)
		if file == "" {
			http.NotFound(w, r)
			return
		}
		body, err := os.ReadFile("testdata/" + file)
		if err != nil {
			t.Error(err)
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

func byID(jobs []RawJob) map[string]RawJob {
	out := map[string]RawJob{}
	for _, j := range jobs {
		out[j.ExternalID] = j
	}
	return out
}

func TestICIMS(t *testing.T) {
	srv, hits := routes(t, func(r *http.Request) string {
		switch {
		case r.URL.Path == "/jobs/search" && r.URL.Query().Get("in_iframe") == "1":
			return map[string]string{"0": "icims-list.html", "1": "icims-list-2.html"}[r.URL.Query().Get("pr")]
		case strings.HasPrefix(r.URL.Path, "/jobs/84032/"):
			return "icims-job.html"
		}
		return ""
	})
	var waited []string
	src := ICIMS{Client: fetch.New(), BaseURL: srv.URL, Wait: func(_ context.Context, host string) error {
		waited = append(waited, host)
		return nil
	}}
	res, err := src.Fetch(context.Background(), "careers-hrblock", "")
	if err != nil || res.Status != StatusOK {
		t.Fatalf("fetch: status=%s err=%v hits=%v", res.Status, err, *hits)
	}
	jobs := byID(res.Jobs)
	if len(res.Jobs) != 5 || len(jobs) != 5 {
		t.Fatalf("jobs = %d, want 5 across two pages", len(res.Jobs))
	}
	j := jobs["84032"]
	if j.Title != "Client Services Social Media Representative, Seasonal" || !strings.Contains(j.HTML, "<h2>About the Role</h2>") {
		t.Fatalf("detail not applied: %+v", j)
	}
	if j.ApplyURL != "https://careers-hrblock.icims.com/jobs/84032/client-services-social-media-representative%2c-seasonal/job" {
		t.Fatalf("apply url = %q", j.ApplyURL)
	}
	if j.WorkplaceHint != "remote" || j.Country != "US" || j.PostedAt == nil || j.Deadline == nil || len(j.Locations) != 1 {
		t.Fatalf("detail fields: %+v", j)
	}
	senior := jobs["83702"]
	if senior.HTML == "" || len(senior.Locations) == 0 || senior.Country != "US" {
		t.Fatalf("list-only job should keep its card summary: %+v", senior)
	}
	for _, h := range *hits {
		if strings.Contains(h, "/jobs/83702/") || strings.Contains(h, "/jobs/83869/") {
			t.Fatalf("fetched detail for a senior job: %s", h)
		}
	}
	if len(waited) != len(*hits) || waited[0] != "careers-hrblock.icims.com" {
		t.Fatalf("waited %v for %d requests", waited, len(*hits))
	}
	if !strings.Contains(string(res.Raw), `"details"`) {
		t.Fatalf("raw keeps no details")
	}

	res, err = ICIMS{Client: fetch.New(), BaseURL: srv.URL + "/missing"}.Fetch(context.Background(), "careers-gone", "")
	if err != nil || res.Status != StatusNotFound {
		t.Fatalf("missing: status=%s err=%v", res.Status, err)
	}
	if _, err := src.Fetch(context.Background(), "bad slug/..", ""); err == nil {
		t.Fatal("bad slug accepted")
	}
}

func TestICIMSPlace(t *testing.T) {
	for in, want := range map[string]string{"US-MO-Kansas City": "Kansas City, MO, US", "CA-ON-Toronto": "Toronto, ON, CA", "Remote": "Remote"} {
		if got := icimsPlace(in); got != want {
			t.Errorf("icimsPlace(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSuccessFactors(t *testing.T) {
	srv, hits := routes(t, func(r *http.Request) string {
		switch {
		case r.URL.Path == "/search/":
			return map[string]string{"0": "successfactors-list.html", "3": "successfactors-list-2.html"}[r.URL.Query().Get("startrow")]
		case strings.HasSuffix(r.URL.Path, "/1451587800/"):
			return "successfactors-job.html"
		}
		return ""
	})
	src := SuccessFactors{Client: fetch.New(), BaseURL: srv.URL, WantDetail: func(title, _ string) bool { return !strings.Contains(title, "Supply Planner") }}
	res, err := src.Fetch(context.Background(), "jobs.kellanova.com", "")
	if err != nil || res.Status != StatusOK {
		t.Fatalf("fetch: status=%s err=%v hits=%v", res.Status, err, *hits)
	}
	jobs := byID(res.Jobs)
	if len(res.Jobs) != 5 || len(jobs) != 5 {
		t.Fatalf("jobs = %d, want 5 across two pages", len(res.Jobs))
	}
	j := jobs["1451587800"]
	if j.Title != "Multi-Craft Maintenance Electrician" || !strings.Contains(j.HTML, "<") || j.PostedAt == nil || j.Deadline == nil || j.Country != "US" {
		t.Fatalf("detail not applied: %+v", j)
	}
	if j.ApplyURL != srv.URL+"/job/Cincinnati-Multi-Craft-Maintenance-Electrician-OH-45227/1451587800/" || len(j.Locations) != 1 || !strings.HasPrefix(j.Locations[0], "Cincinnati, OH") {
		t.Fatalf("list fields: %+v", j)
	}
	for _, h := range *hits {
		if strings.Contains(h, "Supply-Planner") {
			t.Fatalf("fetched detail for an unwanted job: %s", h)
		}
	}
	if len(*hits) != 2+4 {
		t.Fatalf("requests = %v", *hits)
	}

	res, err = SuccessFactors{Client: fetch.New(), BaseURL: srv.URL + "/missing"}.Fetch(context.Background(), "jobs.gone.example", "")
	if err != nil || res.Status != StatusNotFound {
		t.Fatalf("missing: status=%s err=%v", res.Status, err)
	}
	if _, err := src.Fetch(context.Background(), "not a host", ""); err == nil {
		t.Fatal("bad slug accepted")
	}
}

func TestSuccessFactorsTiles(t *testing.T) {
	body, err := os.ReadFile("testdata/successfactors-tiles.html")
	if err != nil {
		t.Fatal(err)
	}
	jobs, err := parseSuccessFactorsRows(body, "https://jobs.boehringer-ingelheim.com")
	if err != nil || len(jobs) != 3 {
		t.Fatalf("tiles: %d jobs, err=%v", len(jobs), err)
	}
	for _, j := range jobs {
		if j.Title == "" || len(j.Locations) != 1 || !strings.HasPrefix(j.ApplyURL, "https://jobs.boehringer-ingelheim.com/job/") {
			t.Fatalf("tile job: %+v", j)
		}
	}
}

func TestOracle(t *testing.T) {
	srv, hits := routes(t, func(r *http.Request) string {
		finder := r.URL.Query().Get("finder")
		switch {
		case strings.HasSuffix(r.URL.Path, "/recruitingCEJobRequisitions") && strings.Contains(finder, "siteNumber=CX_45001,") && strings.Contains(finder, "offset=0,"):
			return "oracle-list.json"
		case strings.HasSuffix(r.URL.Path, "/recruitingCEJobRequisitionDetails") && strings.Contains(finder, `Id="333295"`):
			return "oracle-detail.json"
		}
		return ""
	})
	src := Oracle{Client: fetch.New(), BaseURL: srv.URL}
	res, err := src.Fetch(context.Background(), "eeho.fa.us2.oraclecloud.com/CX_45001", "")
	if err != nil || res.Status != StatusOK {
		t.Fatalf("fetch: status=%s err=%v hits=%v", res.Status, err, *hits)
	}
	jobs := byID(res.Jobs)
	if len(res.Jobs) != 3 || len(jobs) != 3 {
		t.Fatalf("jobs = %d, want 3", len(res.Jobs))
	}
	j := jobs["333295"]
	if !strings.Contains(j.HTML, "<h3>Responsibilities</h3>") || j.PostedAt == nil || j.Country != "US" || len(j.Locations) == 0 {
		t.Fatalf("detail not applied: %+v", j)
	}
	if j.ApplyURL != "https://eeho.fa.us2.oraclecloud.com/hcmUI/CandidateExperience/en/sites/CX_45001/job/333295" {
		t.Fatalf("apply url = %q", j.ApplyURL)
	}
	for _, j := range res.Jobs {
		if j.Title == "" || j.ApplyURL == "" || j.PostedAt == nil {
			t.Fatalf("list job: %+v", j)
		}
	}
	if len(*hits) != 1+1 {
		t.Fatalf("requests = %d: %v", len(*hits), *hits)
	}
	if got := src.BoardHost("eeho.fa.us2.oraclecloud.com/CX_45001"); got != "eeho.fa.us2.oraclecloud.com" {
		t.Fatalf("BoardHost = %q", got)
	}
	for _, bad := range []string{"eeho.fa.us2.oraclecloud.com", "/CX_1", "host/CX 1"} {
		if _, err := src.Fetch(context.Background(), bad, ""); err == nil {
			t.Fatalf("bad slug %q accepted", bad)
		}
	}
}

func TestParseLooseTime(t *testing.T) {
	for _, s := range []string{"2026-12-16", "2026-12-16T13:05:51+00:00", "2026-12-16T05:00:00.000Z", "Wed Dec 16 08:00:00 UTC 2026", "12/16/2026"} {
		if got := parseLooseTime(s); got == nil || got.Year() != 2026 || got.Day() != 16 {
			t.Errorf("parseLooseTime(%q) = %v", s, got)
		}
	}
	if parseLooseTime("soon") != nil {
		t.Error("parsed nonsense")
	}
}
