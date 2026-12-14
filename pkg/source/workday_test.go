package source

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"tadpole.work/tadpole/pkg/fetch"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func workdayServer(t *testing.T, details *atomic.Int32) *httptest.Server {
	t.Helper()
	list1, list2, detail := readFixture(t, "workday-list-1.json"), readFixture(t, "workday-list-2.json"), readFixture(t, "workday-detail.json")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != fetch.UserAgent {
			t.Errorf("User-Agent = %q", r.Header.Get("User-Agent"))
		}
		switch {
		case strings.Contains(r.URL.Path, "/wrong_site/"):
			w.WriteHeader(http.StatusUnprocessableEntity)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/wday/cxs/blackrock/BlackRock_Professional/jobs"):
			var q struct {
				Offset int `json:"offset"`
				Limit  int `json:"limit"`
			}
			b, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(b, &q); err != nil {
				t.Errorf("list body: %v", err)
			}
			if q.Limit != workdayPageSize {
				t.Errorf("limit = %d", q.Limit)
			}
			if q.Offset == 0 {
				_, _ = w.Write(list1)
			} else {
				_, _ = w.Write(list2)
			}
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "Java-Engineer"):
			details.Add(1)
			_, _ = w.Write(detail)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestWorkday(t *testing.T) {
	var details, waits atomic.Int32
	srv := workdayServer(t, &details)
	wd := Workday{Client: fetch.New(), BaseURL: srv.URL, Wait: func(context.Context, string) error {
		waits.Add(1)
		return nil
	}}

	res, err := wd.Fetch(context.Background(), "blackrock/wd1/BlackRock_Professional", "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != StatusOK {
		t.Fatalf("status = %s", res.Status)
	}
	if len(res.Jobs) != 3 {
		t.Fatalf("jobs = %d, want 3 across two pages", len(res.Jobs))
	}
	if got := details.Load(); got != 1 {
		t.Errorf("detail requests = %d, want 1: senior titles are listed only", got)
	}
	if got := waits.Load(); got != 3 {
		t.Errorf("limiter waits = %d, want 3 (two list pages, one detail)", got)
	}

	j := res.Jobs[0]
	if j.Title != "Associate, Java Engineer, BGM Data & Analytics" {
		t.Errorf("title = %q", j.Title)
	}
	if len(j.Locations) == 0 || j.Locations[0] != "London, Greater London, United Kingdom" {
		t.Errorf("locations = %q", j.Locations)
	}
	if j.HTML == "" {
		t.Error("detail description missing")
	}
	if j.Deadline == nil || !j.Deadline.Equal(time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("deadline = %v", j.Deadline)
	}
	if j.PostedAt == nil || !j.PostedAt.Equal(time.Date(2026, 10, 20, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("posted = %v", j.PostedAt)
	}
	if !strings.HasPrefix(j.ApplyURL, "https://blackrock.wd1.myworkdayjobs.com/BlackRock_Professional/job/") {
		t.Errorf("apply url = %q", j.ApplyURL)
	}

	senior := res.Jobs[1]
	if senior.HTML != "" || senior.Deadline != nil {
		t.Error("a senior posting should come from the list alone")
	}
	if senior.ApplyURL != srv.URL+"/BlackRock_Professional"+senior.ExternalID {
		t.Errorf("list-only apply url = %q", senior.ApplyURL)
	}

	var raw struct {
		Pages   []json.RawMessage          `json:"pages"`
		Details map[string]json.RawMessage `json:"details"`
	}
	if err := json.Unmarshal(res.Raw, &raw); err != nil {
		t.Fatal(err)
	}
	if len(raw.Pages) != 2 || len(raw.Details) != 1 {
		t.Errorf("raw has %d pages and %d details", len(raw.Pages), len(raw.Details))
	}
}

func TestWorkdayWantDetail(t *testing.T) {
	var details atomic.Int32
	srv := workdayServer(t, &details)
	wd := Workday{Client: fetch.New(), BaseURL: srv.URL, WantDetail: func(string, string) bool { return false }}
	res, err := wd.Fetch(context.Background(), "blackrock/wd1/BlackRock_Professional", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Jobs) != 3 || details.Load() != 0 {
		t.Errorf("jobs = %d, detail requests = %d; want every posting listed and no details", len(res.Jobs), details.Load())
	}
}

func TestWorkdayUnknownSite(t *testing.T) {
	var details atomic.Int32
	srv := workdayServer(t, &details)
	res, err := Workday{Client: fetch.New(), BaseURL: srv.URL}.Fetch(context.Background(), "blackrock/wd1/wrong_site", "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != StatusNotFound {
		t.Errorf("status = %s, want not_found", res.Status)
	}
}

func TestWorkdaySlug(t *testing.T) {
	for _, s := range []string{"", "blackrock", "blackrock/wd1", "blackrock//site", "a/b/c/d"} {
		if _, err := parseWorkdaySlug(s); err == nil {
			t.Errorf("parseWorkdaySlug(%q) accepted", s)
		}
	}
}
