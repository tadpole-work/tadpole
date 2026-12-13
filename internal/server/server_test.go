package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tadpole.work/tadpole/internal/crawl"
	"tadpole.work/tadpole/internal/metrics"
)

type fakeDB struct{ err error }

func (f fakeDB) Ping(context.Context) error { return f.err }

type fakeRunner struct{ ids []string }

func (f *fakeRunner) Run(_ context.Context, _ string, ids []string) (crawl.Summary, error) {
	f.ids = ids
	return crawl.Summary{RunID: "r1", Companies: len(ids)}, nil
}

func newServer(dbErr error, r *fakeRunner) http.Handler {
	s := &Server{DB: fakeDB{dbErr}, Crawler: r, AdminToken: "secret-token-1234", Version: "test",
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), BaseCtx: context.Background()}
	return s.Handler()
}

func do(h http.Handler, method, path, auth, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHealthz(t *testing.T) {
	if rec := do(newServer(nil, &fakeRunner{}), "GET", "/healthz", "", ""); rec.Code != 200 {
		t.Fatalf("healthy: %d", rec.Code)
	}
	if rec := do(newServer(errors.New("down"), &fakeRunner{}), "GET", "/healthz", "", ""); rec.Code != 503 {
		t.Fatalf("db down: %d", rec.Code)
	}
}

func TestAdminCrawlAuth(t *testing.T) {
	r := &fakeRunner{}
	h := newServer(nil, r)
	if rec := do(h, "POST", "/admin/crawl", "", ""); rec.Code != 401 {
		t.Fatalf("no token: %d", rec.Code)
	}
	if rec := do(h, "POST", "/admin/crawl", "Bearer wrong", ""); rec.Code != 401 {
		t.Fatalf("wrong token: %d", rec.Code)
	}
	rec := do(h, "POST", "/admin/crawl", "Bearer secret-token-1234", `{"companyIds":["c1"],"wait":true}`)
	if rec.Code != 200 || len(r.ids) != 1 {
		t.Fatalf("valid: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, "POST", "/admin/crawl", "Bearer secret-token-1234", `{"nope":1}`); rec.Code != 400 {
		t.Fatalf("unknown field: %d", rec.Code)
	}
}

func TestMetrics(t *testing.T) {
	m := metrics.New()
	m.Requests.WithLabelValues("greenhouse", "ok").Inc()
	s := &Server{DB: fakeDB{}, Crawler: &fakeRunner{}, AdminToken: "secret-token-1234",
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), BaseCtx: context.Background(), Metrics: m.Registry}
	rec := do(s.Handler(), "GET", "/metrics", "", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `crawl_requests_total{ats="greenhouse",status="ok"} 1`) {
		t.Fatalf("metrics: %d %s", rec.Code, rec.Body.String()[:min(200, rec.Body.Len())])
	}
}
