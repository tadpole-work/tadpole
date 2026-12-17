package discover

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tadpole.work/tadpole/pkg/fetch"
	"tadpole.work/tadpole/pkg/source"
)

type genericFake struct{ jobs []source.RawJob }

func (g genericFake) Host() string { return source.GenericATS }
func (g genericFake) Fetch(_ context.Context, slug, _ string) (source.Result, error) {
	if len(g.jobs) == 0 {
		return source.Result{Status: source.StatusOK}, nil
	}
	return source.Result{Status: source.StatusOK, Jobs: g.jobs}, nil
}

func TestDiscoverFallsBackToGeneric(t *testing.T) {
	ctx := context.Background()
	structured := []source.RawJob{{Title: "Intern"}, {Title: "Graduate", Heuristic: true}}
	sources := source.Registry{source.GenericATS: genericFake{structured}, "lever": fakeSource{source.StatusOK}}
	got, err := (Discoverer{Sources: sources}).Discover(ctx, "https://Careers.acme.example/jobs/?utm_source=x#top")
	if err != nil || got.ATS != source.GenericATS || got.BoardSlug != "https://careers.acme.example/jobs" || got.Jobs != 2 || got.Heuristic {
		t.Fatalf("structured postings: got %+v, %v", got, err)
	}

	links := []source.RawJob{{Title: "Intern", Heuristic: true}}
	sources = source.Registry{source.GenericATS: genericFake{links}, "lever": fakeSource{source.StatusOK}}
	if got, err := (Discoverer{Sources: sources}).Discover(ctx, "https://careers.acme.example/jobs"); err != nil || got.ATS != "lever" {
		t.Fatalf("a board found by probing should beat links scraped from the page: %+v, %v", got, err)
	}
	sources = source.Registry{source.GenericATS: genericFake{links}, "lever": fakeSource{source.StatusNotFound}}
	_, err = (Discoverer{Sources: sources}).Discover(ctx, "https://careers.acme.example/jobs")
	if !errors.Is(err, ErrNotFound) || !strings.Contains(err.Error(), "only 1 job-like pages") || !strings.Contains(err.Error(), "landing page") {
		t.Fatalf("a few scraped links should read as a landing page: %v", err)
	}
	many := make([]source.RawJob, minHeuristicJobs)
	for i := range many {
		many[i] = source.RawJob{Title: "Intern", Heuristic: true}
	}
	sources = source.Registry{source.GenericATS: genericFake{many}, "lever": fakeSource{source.StatusNotFound}}
	if got, err := (Discoverer{Sources: sources}).Discover(ctx, "https://careers.acme.example/jobs"); err != nil || got.ATS != source.GenericATS || !got.Heuristic || got.Jobs != minHeuristicJobs {
		t.Fatalf("links only: %+v, %v", got, err)
	}
	sources = source.Registry{source.GenericATS: genericFake{}, "lever": fakeSource{source.StatusNotFound}}
	if _, err := (Discoverer{Sources: sources}).Discover(ctx, "https://careers.acme.example/jobs"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no postings: %v", err)
	}
}

type countingRenderer struct {
	body  string
	calls *int
}

func (c countingRenderer) Render(context.Context, string) ([]byte, error) {
	*c.calls++
	return []byte(c.body), nil
}

func TestDiscoverFindsBoardLinksAfterRendering(t *testing.T) {
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`<html><body><div id="app"></div><script src="/app.js"></script></body></html>`))
	}))
	defer srv.Close()
	calls := 0
	g := source.NewGeneric(nil, nil)
	g.Client = fetch.New()
	g.Render = countingRenderer{body: `<a href="https://jobs.ashbyhq.com/Talos-Trading/020ee9f6">Engineer</a>`, calls: &calls}
	sources := source.Registry{source.GenericATS: g, "ashby": fakeSource{source.StatusOK}}
	got, err := (Discoverer{Sources: sources, Pages: fetch.New()}).Discover(ctx, srv.URL+"/careers")
	if err != nil || got.ATS != "ashby" || got.BoardSlug != "Talos-Trading" || got.Guessed {
		t.Fatalf("got %+v, %v", got, err)
	}

	calls = 0
	g.Render = countingRenderer{body: `<p>No vacancies</p>`, calls: &calls}
	sources = source.Registry{source.GenericATS: g, "ashby": fakeSource{source.StatusNotFound}}
	if _, err := (Discoverer{Sources: sources, Pages: fetch.New()}).Discover(ctx, srv.URL+"/careers"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an empty rendered page: %v", err)
	}
	if calls != 1 {
		t.Errorf("one discovery should render the page once, rendered %d times", calls)
	}
}
