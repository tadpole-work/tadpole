package crawl

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"tadpole.work/tadpole/pkg/fetch"
	"tadpole.work/tadpole/pkg/metrics"
	"tadpole.work/tadpole/pkg/ratelimit"
	"tadpole.work/tadpole/pkg/source"
	"tadpole.work/tadpole/pkg/store"
)

const genericPage = `<!doctype html><html><head><script type="application/ld+json">[
{"@type":"JobPosting","title":"Software Engineering Intern","url":"/careers/jobs/1-intern","jobLocation":{"address":{"addressLocality":"London","addressCountry":"GB"}},"description":"<p>Ten weeks.</p>"}
%s]</script></head><body></body></html>`

const secondPosting = `,{"@type":"JobPosting","title":"Graduate Analyst","url":"/careers/jobs/2-analyst","jobLocationType":"TELECOMMUTE","applicantLocationRequirements":{"@type":"Country","name":"United Kingdom"}}`

func TestGenericSourceLifecycle(t *testing.T) {
	var withSecond atomic.Bool
	withSecond.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/careers" {
			http.NotFound(w, r)
			return
		}
		extra := ""
		if withSecond.Load() {
			extra = secondPosting
		}
		_, _ = io.WriteString(w, fmt.Sprintf(genericPage, extra))
	}))
	defer srv.Close()

	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "tadpole.db")
	st, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	board := srv.URL + "/careers"
	if _, err := st.AddCompanies(ctx, []store.Seed{{Name: "Acme", ATS: source.GenericATS, BoardSlug: board, CareersURL: board}}); err != nil {
		t.Fatal(err)
	}
	company := store.CompanyID(source.GenericATS, board)
	db, err := sql.Open("sqlite", path+"?_pragma=query_only(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	limiter := ratelimit.New(1000, 100)
	gen := source.Generic{Client: &fetch.Client{HTTP: srv.Client(), Backoff: time.Millisecond, MaxBody: 1 << 20}, Wait: limiter.Wait}
	c := &Crawler{Store: st, Sources: source.Registry{source.GenericATS: gen}, Limiter: limiter,
		Concurrency: 1, Interval: time.Hour, Owner: "test",
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Metrics: metrics.New()}
	run := func() Summary {
		t.Helper()
		sum, err := c.Run(ctx, "manual", []string{company})
		if err != nil || sum.Errors != 0 {
			t.Fatalf("run: %+v %v", sum, err)
		}
		return sum
	}
	status := func(url string) (s string, mode string) {
		t.Helper()
		if err := db.QueryRow(`SELECT status, work_mode FROM jobs WHERE company_id = ? AND external_id = ?`,
			company, source.GenericExternalID(url)).Scan(&s, &mode); err != nil {
			t.Fatalf("%s: %v", url, err)
		}
		return s, mode
	}

	if sum := run(); sum.JobsNew != 2 {
		t.Fatalf("run 1: %+v", sum)
	}
	if _, mode := status(srv.URL + "/careers/jobs/2-analyst"); mode != "remote" {
		t.Errorf("TELECOMMUTE work mode = %q", mode)
	}
	if sum := run(); sum.JobsNew != 0 {
		t.Fatalf("run 2 re-added jobs: %+v", sum)
	}
	withSecond.Store(false)
	for range 3 {
		run()
	}
	if s, _ := status(srv.URL + "/careers/jobs/2-analyst"); s != "closed" {
		t.Errorf("vanished posting status = %q, want closed", s)
	}
	if s, _ := status(srv.URL + "/careers/jobs/1-intern"); s != "open" {
		t.Errorf("listed posting status = %q", s)
	}
}
