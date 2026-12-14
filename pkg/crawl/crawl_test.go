package crawl

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"tadpole.work/tadpole/pkg/blob"
	"tadpole.work/tadpole/pkg/breaker"
	"tadpole.work/tadpole/pkg/fetch"
	"tadpole.work/tadpole/pkg/metrics"
	"tadpole.work/tadpole/pkg/ratelimit"
	"tadpole.work/tadpole/pkg/source"
	"tadpole.work/tadpole/pkg/store"
)

type scripted struct{ result source.Result }

func (s *scripted) Host() string { return "scripted.example" }
func (s *scripted) Fetch(context.Context, string, string) (source.Result, error) {
	return s.result, nil
}

func posting(id, title, loc, html string) source.RawJob {
	posted := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	return source.RawJob{ExternalID: id, Title: title, Locations: []string{loc},
		ApplyURL: "https://jobs.example/" + id, HTML: html, PostedAt: &posted}
}

var (
	ukIntern = posting("A", "Software Engineering Intern", "London", "<p>Join our London team for 10 weeks.</p>")
	ukSenior = posting("B", "Senior Backend Engineer", "London", "<p>Lead our payments platform.</p>")
	usIntern = posting("C", "Software Engineering Intern", "New York, NY", "<p>Join our New York team.</p>")
	ukRepost = posting("D", "Software Engineering Intern", "London", "<p>Join our London team for 10 weeks.</p>")
	sfIntern = posting("E", "Software Engineering Intern", "San Francisco, CA", "<p>Join our New York team.</p>")
	usEdited = posting("C", "Software Engineering Intern", "New York, NY", "<p>Join our New York team. Updated.</p>")
)

func okResult(jobs ...source.RawJob) source.Result {
	return source.Result{Status: source.StatusOK, HTTPStatus: 200, ETag: `"v"`, Raw: []byte(`{}`), Jobs: jobs}
}

type harness struct {
	t       *testing.T
	crawler *Crawler
	src     *scripted
	db      *sql.DB
	company string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "tadpole.db")
	st, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.AddCompanies(ctx, []store.Seed{{Name: "Acme", ATS: "greenhouse", BoardSlug: "acme"}}); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path+"?_pragma=query_only(1)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	src := &scripted{}
	return &harness{t: t, src: src, db: db, company: store.CompanyID("greenhouse", "acme"), crawler: &Crawler{
		Store: st, Sources: source.Registry{"greenhouse": src}, Limiter: ratelimit.New(1000, 100),
		Concurrency: 2, Interval: time.Hour, Owner: "test",
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Metrics: metrics.New(),
	}}
}

func (h *harness) run(r source.Result) Summary {
	h.t.Helper()
	h.src.result = r
	sum, err := h.crawler.Run(context.Background(), "manual", []string{h.company})
	if err != nil {
		h.t.Fatal(err)
	}
	return sum
}

type jobState struct {
	status    string
	missed    int
	duplicate bool
	lastSeen  int64
}

func (h *harness) state(ext string) jobState {
	h.t.Helper()
	var s jobState
	if err := h.db.QueryRow(`SELECT status, missed_crawls, duplicate_of IS NOT NULL, last_seen_at FROM jobs
		WHERE company_id = ? AND external_id = ?`, h.company, ext).Scan(&s.status, &s.missed, &s.duplicate, &s.lastSeen); err != nil {
		h.t.Fatalf("%s: %v", ext, err)
	}
	return s
}

func TestIngestLifecycle(t *testing.T) {
	h := newHarness(t)

	sum := h.run(okResult(ukIntern, ukSenior, usIntern, ukRepost, sfIntern))
	if sum.JobsNew != 5 {
		t.Fatalf("run 1: %+v", sum)
	}
	if !h.state("D").duplicate || h.state("A").duplicate {
		t.Fatal("run 1: the repost D should be a duplicate of A")
	}
	if h.state("E").duplicate {
		t.Fatal("run 1: the same role in another city is not a duplicate")
	}

	sum = h.run(okResult(usEdited, ukRepost))
	if sum.JobsUpdated != 1 || h.state("A").missed != 1 || h.state("B").missed != 1 {
		t.Fatalf("run 2: %+v A=%+v B=%+v", sum, h.state("A"), h.state("B"))
	}

	h.run(okResult(usEdited, ukRepost))
	sum = h.run(okResult(usEdited, ukRepost))
	if sum.JobsClosed != 3 || h.state("A").status != "closed" || h.state("B").status != "closed" {
		t.Fatalf("run 4: %+v", sum)
	}
	if h.state("D").duplicate {
		t.Fatal("run 4: D should be released when its canonical job closes")
	}

	h.run(okResult(ukIntern, usEdited, ukRepost))
	if a := h.state("A"); a.status != "open" || a.missed != 0 {
		t.Fatalf("run 5: A should reopen, got %+v", a)
	}

	before := h.state("A").lastSeen
	time.Sleep(2 * time.Millisecond)
	sum = h.run(source.Result{Status: source.StatusNotModified, HTTPStatus: 304, ETag: `"v"`})
	if after := h.state("A"); sum.NotModified != 1 || after.lastSeen <= before || after.missed != 0 {
		t.Fatalf("304: %+v before=%d after=%+v", sum, before, after)
	}
}

func TestScheduledRunSkipsRecentlyCrawledAndReleasesLeases(t *testing.T) {
	h := newHarness(t)
	h.run(okResult(ukIntern))
	var leased int
	if err := h.db.QueryRow(`SELECT count(*) FROM companies WHERE lease_until IS NOT NULL`).Scan(&leased); err != nil || leased != 0 {
		t.Fatalf("leases left behind: %d %v", leased, err)
	}
	sum, err := h.crawler.Run(context.Background(), "schedule", nil)
	if err != nil || sum.Companies != 0 {
		t.Fatalf("a company crawled under an hour ago was crawled again: %+v %v", sum, err)
	}
}

func TestKeepRawWritesPayload(t *testing.T) {
	h := newHarness(t)
	dir := t.TempDir()
	h.crawler.KeepRaw = blob.FS{Root: dir}
	h.run(okResult(ukIntern))
	matches, _ := filepath.Glob(filepath.Join(dir, "greenhouse/acme/*/*.json.gz"))
	if len(matches) != 1 {
		t.Fatalf("raw payload not stored: %v", matches)
	}
}

type failingSource struct{ calls atomic.Int32 }

func (f *failingSource) Host() string { return "down.example" }
func (f *failingSource) Fetch(context.Context, string, string) (source.Result, error) {
	f.calls.Add(1)
	return source.Result{Status: source.StatusError, HTTPStatus: 503}, errors.New("unexpected HTTP 503")
}

func TestBreakerStopsRequestsToAFailingHost(t *testing.T) {
	h := newHarness(t)
	var extra []store.Seed
	for _, slug := range []string{"b", "c", "d", "e"} {
		extra = append(extra, store.Seed{Name: slug, ATS: "greenhouse", BoardSlug: slug})
	}
	if _, err := h.crawler.Store.AddCompanies(context.Background(), extra); err != nil {
		t.Fatal(err)
	}
	down := &failingSource{}
	h.crawler.Sources = source.Registry{"greenhouse": down}
	h.crawler.Breaker = breaker.New(3, time.Minute)
	h.crawler.Concurrency = 1
	sum, err := h.crawler.Run(context.Background(), "manual", nil)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Errors != 5 || down.calls.Load() != 3 {
		t.Fatalf("errors=%d requests=%d, want 5 errors from only 3 requests", sum.Errors, down.calls.Load())
	}
}

type challengedSource struct{ calls atomic.Int32 }

func (c *challengedSource) Host() string { return "blocked.example" }
func (c *challengedSource) Fetch(context.Context, string, string) (source.Result, error) {
	c.calls.Add(1)
	return source.Result{Status: source.StatusError}, fmt.Errorf("%w (blocked.example)", fetch.ErrChallenged)
}

func TestBotChallengePausesTheHostAfterOneRequest(t *testing.T) {
	h := newHarness(t)
	var extra []store.Seed
	for _, slug := range []string{"b", "c", "d"} {
		extra = append(extra, store.Seed{Name: slug, ATS: "greenhouse", BoardSlug: slug})
	}
	if _, err := h.crawler.Store.AddCompanies(context.Background(), extra); err != nil {
		t.Fatal(err)
	}
	blocked := &challengedSource{}
	h.crawler.Sources = source.Registry{"greenhouse": blocked}
	h.crawler.Breaker = breaker.New(3, time.Minute)
	h.crawler.Concurrency = 1
	sum, err := h.crawler.Run(context.Background(), "manual", nil)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Errors != 4 || blocked.calls.Load() != 1 {
		t.Fatalf("errors=%d requests=%d, want 4 errors from 1 request", sum.Errors, blocked.calls.Load())
	}
}
