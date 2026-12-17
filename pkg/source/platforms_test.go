package source

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"tadpole.work/tadpole/pkg/fetch"
)

func waits(hosts *[]string) func(context.Context, string) error {
	return func(_ context.Context, host string) error {
		*hosts = append(*hosts, host)
		return nil
	}
}

func onlyHost(t *testing.T, hosts []string, want string) {
	t.Helper()
	if len(hosts) == 0 {
		t.Fatal("no host waits")
	}
	for _, h := range hosts {
		if h != want {
			t.Fatalf("waited on %q, want only %q", h, want)
		}
	}
}

func TestEightfold(t *testing.T) {
	srv, hits := routes(t, func(r *http.Request) string {
		if r.URL.Query().Get("domain") != "hsbc.com" {
			return ""
		}
		switch r.URL.Path {
		case "/api/apply/v2/jobs":
			return map[string]string{"0": "eightfold-list-1.json", "2": "eightfold-list-2.json"}[r.URL.Query().Get("start")]
		case "/api/apply/v2/jobs/563774612822759":
			return "eightfold-detail.json"
		}
		return ""
	})
	var waited []string
	src := Eightfold{Client: fetch.New(), BaseURL: srv.URL, Wait: waits(&waited)}
	res, err := src.Fetch(context.Background(), "hsbc.eightfold.ai/hsbc.com", "")
	if err != nil || res.Status != StatusOK {
		t.Fatalf("fetch: status=%s err=%v hits=%v", res.Status, err, *hits)
	}
	jobs := byID(res.Jobs)
	if len(res.Jobs) != 3 || len(jobs) != 3 {
		t.Fatalf("jobs = %d, want 3 across two pages", len(res.Jobs))
	}
	j := jobs["563774612822759"]
	if j.Title != "Universal Banker" || !strings.Contains(j.HTML, "<p") || j.PostedAt == nil {
		t.Fatalf("detail not applied: %+v", j)
	}
	if j.ApplyURL != "https://portal.careers.hsbc.com/careers/job/563774612822759" || len(j.Locations) != 1 || j.Locations[0] != "Sheffield, United Kingdom" || j.WorkplaceHint != "onsite" {
		t.Fatalf("fields: %+v", j)
	}
	if m := jobs["563774612831563"]; m.HTML != "" {
		t.Fatalf("senior role fetched detail: %+v", m)
	}
	if len(*hits) != 4 {
		t.Fatalf("hits = %v, want two pages and two non-senior details", *hits)
	}
	onlyHost(t, waited, "hsbc.eightfold.ai")
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(res.Raw, &raw); err != nil || raw["details"] == nil {
		t.Fatalf("raw = %s", res.Raw)
	}
}

func TestEightfoldMissingAndBadSlug(t *testing.T) {
	srv, _ := routes(t, func(*http.Request) string { return "" })
	src := Eightfold{Client: fetch.New(), BaseURL: srv.URL}
	if res, err := src.Fetch(context.Background(), "x.eightfold.ai/x.com", ""); err != nil || res.Status != StatusNotFound {
		t.Fatalf("missing board: %s %v", res.Status, err)
	}
	if res, err := src.Fetch(context.Background(), "hsbc.eightfold.ai", ""); err == nil || res.Status != StatusError {
		t.Fatalf("bad slug: %s %v", res.Status, err)
	}
}

func TestOleeoPaged(t *testing.T) {
	srv, hits := routes(t, func(r *http.Request) string {
		switch {
		case r.URL.Path == "/vx/lang-en-GB/mobile-0/appcentre-1/brand-2/candidate/jobboard/vacancy/1/adv/":
			return map[string]string{"": "oleeo-adv-1.html", "50": "oleeo-adv-2.html"}[r.URL.Query().Get("start")]
		case strings.Contains(r.URL.Path, "/opp/27968-"):
			return "oleeo-opp.html"
		}
		return ""
	})
	var waited []string
	src := Oleeo{Client: fetch.New(), BaseURL: srv.URL, Wait: waits(&waited)}
	res, err := src.Fetch(context.Background(), "fco.tal.net/1/2/1", "")
	if err != nil || res.Status != StatusOK {
		t.Fatalf("fetch: status=%s err=%v hits=%v", res.Status, err, *hits)
	}
	jobs := byID(res.Jobs)
	if len(res.Jobs) != 3 || len(jobs) != 3 {
		t.Fatalf("jobs = %d, want 3 across two pages: %v", len(res.Jobs), *hits)
	}
	head := jobs["27966"]
	if head.Title != "Head of Environment and Economic Diplomacy - British Embassy Quito" || len(head.Locations) != 1 || head.Locations[0] != "Quito" || head.Deadline == nil || head.HTML != "" {
		t.Fatalf("list fields: %+v", head)
	}
	if !strings.HasPrefix(head.ApplyURL, "https://fco.tal.net/vx/") || strings.Contains(head.ApplyURL, "/xf-") {
		t.Fatalf("apply url = %q", head.ApplyURL)
	}
	if j := jobs["27968"]; !strings.Contains(j.HTML, "<h3>Job description</h3>") {
		t.Fatalf("detail not applied: %+v", j)
	}
	onlyHost(t, waited, "fco.tal.net")
}

func TestOleeoBoardFallback(t *testing.T) {
	srv, hits := routes(t, func(r *http.Request) string {
		switch r.URL.Path {
		case "/vx/lang-en-GB/mobile-0/appcentre-a36/brand-7/candidate/jobboard/vacancy/3/adv/":
			return "avature-search-empty.html"
		case "/vx/lang-en-GB/mobile-0/appcentre-a36/brand-7/candidate/jobboard/vacancy/3/":
			return "oleeo-board.html"
		}
		if strings.Contains(r.URL.Path, "/opp/3905-") {
			return "oleeo-opp.html"
		}
		return ""
	})
	src := Oleeo{Client: fetch.New(), BaseURL: srv.URL}
	res, err := src.Fetch(context.Background(), "recruitmentservices.applicationtrack.com/a36/7/3", "")
	if err != nil || res.Status != StatusOK || len(res.Jobs) != 1 {
		t.Fatalf("fetch: status=%s err=%v jobs=%d hits=%v", res.Status, err, len(res.Jobs), *hits)
	}
	j := res.Jobs[0]
	if j.ExternalID != "3905" || j.Title != "NCSC Security Verification and Testing Assurance Specialist Ref. 3905" || j.Locations[0] != "Cheltenham,London,Manchester" {
		t.Fatalf("list fields: %+v", j)
	}
	if j.Deadline == nil || j.Deadline.Format("2006-01-02 15:04") != "2027-01-04 23:55" || !strings.Contains(j.HTML, "GCHQ") {
		t.Fatalf("detail fields: %+v", j)
	}
	if !strings.HasPrefix(j.ApplyURL, "https://recruitmentservices.applicationtrack.com/vx/") {
		t.Fatalf("apply url = %q", j.ApplyURL)
	}
}

func TestOleeoMissingAndBadSlug(t *testing.T) {
	srv, _ := routes(t, func(*http.Request) string { return "" })
	src := Oleeo{Client: fetch.New(), BaseURL: srv.URL}
	if res, err := src.Fetch(context.Background(), "nobody.tal.net/1/2/1", ""); err != nil || res.Status != StatusNotFound {
		t.Fatalf("missing board: %s %v", res.Status, err)
	}
	if res, err := src.Fetch(context.Background(), "fco.tal.net/1/2", ""); err == nil || res.Status != StatusError {
		t.Fatalf("bad slug: %s %v", res.Status, err)
	}
}

func TestPhenom(t *testing.T) {
	var widget map[string]any
	srv, hits := routes(t, func(r *http.Request) string {
		switch r.URL.Path {
		case "/us/en/search-results":
			return "phenom-search.html"
		case "/widgets":
			body, _ := io.ReadAll(r.Body)
			if r.Method != http.MethodPost || json.Unmarshal(body, &widget) != nil {
				return ""
			}
			return "phenom-widgets.json"
		case "/us/en/job/R-295660":
			return "phenom-job.html"
		}
		return ""
	})
	var waited []string
	src := Phenom{Client: fetch.New(), BaseURL: srv.URL, Wait: waits(&waited)}
	res, err := src.Fetch(context.Background(), "careers.mastercard.com/us/en", "")
	if err != nil || res.Status != StatusOK {
		t.Fatalf("fetch: status=%s err=%v hits=%v", res.Status, err, *hits)
	}
	jobs := byID(res.Jobs)
	if len(res.Jobs) != 3 || len(jobs) != 3 {
		t.Fatalf("jobs = %d, want 3 from the widget API", len(res.Jobs))
	}
	if widget["lang"] != "en_us" || widget["country"] != "us" || widget["ddoKey"] != "refineSearch" || widget["from"] != float64(0) {
		t.Fatalf("widget request = %v", widget)
	}
	j := jobs["R-295660"]
	if j.Title != "Executive Assistant" || !strings.Contains(j.HTML, "<p") || j.PostedAt == nil || len(j.Locations) == 0 {
		t.Fatalf("detail not applied: %+v", j)
	}
	if j.ApplyURL != "https://careers.mastercard.com/us/en/job/R-295660" {
		t.Fatalf("apply url = %q", j.ApplyURL)
	}
	if multi := jobs["R-273006"]; len(multi.Locations) != 4 || multi.HTML != "" {
		t.Fatalf("multi location: %+v", multi)
	}
	onlyHost(t, waited, "careers.mastercard.com")
}

func TestPhenomNotPhenom(t *testing.T) {
	srv, _ := routes(t, func(r *http.Request) string {
		if r.URL.Path == "/search-results" {
			return "avature-search-empty.html"
		}
		return ""
	})
	src := Phenom{Client: fetch.New(), BaseURL: srv.URL}
	if res, err := src.Fetch(context.Background(), "jobs.example.com", ""); err != nil || res.Status != StatusNotFound {
		t.Fatalf("no ddo: %s %v", res.Status, err)
	}
	if res, err := src.Fetch(context.Background(), "jobs.example.com/us/en", ""); err != nil || res.Status != StatusNotFound {
		t.Fatalf("missing page: %s %v", res.Status, err)
	}
}

func TestAvature(t *testing.T) {
	srv, hits := routes(t, func(r *http.Request) string {
		switch {
		case r.URL.Path == "/careers/SearchJobs/":
			return map[string]string{"0": "avature-search.html", "2": "avature-search-2.html", "3": "avature-search-empty.html"}[r.URL.Query().Get("jobOffset")]
		case strings.HasSuffix(r.URL.Path, "/46594"):
			return "avature-job.html"
		}
		return ""
	})
	var waited []string
	src := Avature{Client: fetch.New(), BaseURL: srv.URL, Wait: waits(&waited)}
	res, err := src.Fetch(context.Background(), "bloomberg.avature.net/careers", "")
	if err != nil || res.Status != StatusOK {
		t.Fatalf("fetch: status=%s err=%v hits=%v", res.Status, err, *hits)
	}
	jobs := byID(res.Jobs)
	if len(res.Jobs) != 3 || len(jobs) != 3 {
		t.Fatalf("jobs = %d, want 3 across two pages: %v", len(res.Jobs), *hits)
	}
	j := jobs["46594"]
	if j.Title != "Training Specialist - Financial Solutions Knowledge Group (FSKG)" || j.Locations[0] != "London, United Kingdom" || !strings.Contains(j.HTML, "Bloomberg") {
		t.Fatalf("detail not applied: %+v", j)
	}
	if j.ApplyURL != "https://bloomberg.avature.net/careers/JobDetail/Training-Specialist-Financial-Solutions-Knowledge-Group-FSKG/46594" {
		t.Fatalf("apply url = %q", j.ApplyURL)
	}
	if s := jobs["46591"]; s.HTML != "" || s.Locations[0] != "New York, New York, United States of America" {
		t.Fatalf("senior role: %+v", s)
	}
	onlyHost(t, waited, "bloomberg.avature.net")
}

func TestAvatureMissingAndBadSlug(t *testing.T) {
	srv, _ := routes(t, func(*http.Request) string { return "" })
	src := Avature{Client: fetch.New(), BaseURL: srv.URL}
	if res, err := src.Fetch(context.Background(), "nobody.avature.net/careers", ""); err != nil || res.Status != StatusNotFound {
		t.Fatalf("missing board: %s %v", res.Status, err)
	}
	if res, err := src.Fetch(context.Background(), "bloomberg.avature.net", ""); err == nil || res.Status != StatusError {
		t.Fatalf("bad slug: %s %v", res.Status, err)
	}
}
