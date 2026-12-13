package feed

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tadpole.work/tadpole/internal/license"
	"tadpole.work/tadpole/internal/normalize"
	"tadpole.work/tadpole/internal/store"
)

type fakeEmbedder struct{}

func (fakeEmbedder) Model() string { return "fake-v1" }

func (fakeEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i, t := range texts {
		if strings.Contains(strings.ToLower(t), "data") {
			out[i] = []float32{0, 1}
		} else {
			out[i] = []float32{1, 0}
		}
	}
	return out, nil
}

type rig struct {
	server *Server
	src    *store.Store
	client *Client
	local  *store.Store
	key    string
	now    time.Time
	run    int
}

func job(ext, title string) normalize.Job {
	return normalize.Job{ExternalID: ext, Title: title, DescriptionMD: title + " role", ApplyURL: "https://jobs.example/" + ext,
		PlaceIDs: []string{"gb:london"}, LocationsRaw: []string{"London"}, CountryCodes: []string{"GB"}, WorkMode: "onsite",
		RuleType: "not_early_careers", RuleTypeConfidence: 0.9, Seniority: "unspecified", DedupKey: ext, ContentHash: ext + title, SimHash: int64(len(ext))}
}

func (r *rig) crawl(t *testing.T, jobs ...normalize.Job) {
	t.Helper()
	ctx := context.Background()
	r.run++
	id := fmt.Sprint("run", r.run)
	_ = r.src.CreateRun(ctx, id, "schedule")
	var listed []string
	for _, j := range jobs {
		listed = append(listed, j.ExternalID)
	}
	if _, err := r.src.RecordCrawl(ctx, store.CrawlOutcome{RunID: id, CompanyID: store.CompanyID("greenhouse", "acme"), Status: "ok", ListedExternalIDs: listed, Jobs: jobs}); err != nil {
		t.Fatal(err)
	}
}

func newRig(t *testing.T) *rig {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	src, err := store.Open(ctx, filepath.Join(dir, "server.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { src.Close() })
	src.RecordChanges(true)
	if _, err := src.AddCompanies(ctx, []store.Seed{{Name: "Acme", ATS: "greenhouse", BoardSlug: "acme"}}); err != nil {
		t.Fatal(err)
	}
	key := license.NewKey()
	if err := src.CreateLicense(ctx, store.NewLicense{ID: "l1", KeyHash: license.Hash(key), Email: "a@example.com", PriceMinor: 4900, Currency: "GBP"}); err != nil {
		t.Fatal(err)
	}
	r := &rig{src: src, key: key, now: time.Now()}
	auth := &license.Authenticator{Store: src, Secret: "secret", Now: func() time.Time { return r.now }}
	r.server = &Server{Store: src, Auth: auth, Embedder: fakeEmbedder{}, SnapshotDir: filepath.Join(dir, "snapshots"),
		Secret: "secret", Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	mux := http.NewServeMux()
	r.server.Register(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	r.server.PublicURL = srv.URL
	local, err := store.Open(ctx, filepath.Join(dir, "local.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { local.Close() })
	r.local = local
	r.client = &Client{BaseURL: srv.URL, Key: key, MachineID: "machine-1"}
	return r
}

func TestSnapshotThenDeltasThenRateLimitThenExpiredCursor(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	r.crawl(t, job("1", "Backend Engineer"), job("2", "Data Scientist"))
	if n, err := r.server.EmbedPending(ctx, 10); err != nil || n != 2 {
		t.Fatalf("embedded %d, %v", n, err)
	}
	if _, err := r.server.BuildSnapshot(ctx); err != nil {
		t.Fatal(err)
	}
	r.crawl(t, job("1", "Backend Engineer"), job("3", "Platform Engineer"))

	res, err := r.client.Sync(ctx, r.local, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res.FromSnapshot || res.Upserted < 3 {
		t.Fatalf("first sync: %+v", res)
	}
	local, _ := r.local.SearchJobs(ctx, store.SearchParams{})
	remote, _ := r.src.SearchJobs(ctx, store.SearchParams{})
	if len(local) != len(remote) || len(remote) != 3 {
		t.Fatalf("after the first sync the local copy should match the server: local %d, server %d", len(local), len(remote))
	}

	var retry *RetryLater
	if _, err := r.client.Sync(ctx, r.local, nil); !errors.As(err, &retry) || retry.After <= 0 {
		t.Fatalf("a second sync within 15 minutes: %v", err)
	}
	r.now = r.now.Add(16 * time.Minute)
	r.crawl(t, job("1", "Backend Engineer"), job("3", "Platform Engineer"), job("4", "Data Engineer"))
	res, err = r.client.Sync(ctx, r.local, nil)
	if err != nil || res.FromSnapshot || res.Upserted != 1 {
		t.Fatalf("incremental sync: %+v %v", res, err)
	}

	if _, err := r.src.CompactChanges(ctx, -time.Hour); err != nil {
		t.Fatal(err)
	}
	r.crawl(t, job("3", "Platform Engineer"), job("4", "Data Engineer"), job("5", "Security Engineer"))
	if _, err := r.server.BuildSnapshot(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := r.local.ApplyFeed(ctx, nil, 1); err != nil {
		t.Fatal(err)
	}
	r.now = r.now.Add(16 * time.Minute)
	res, err = r.client.Sync(ctx, r.local, nil)
	if err != nil || !res.FromSnapshot {
		t.Fatalf("an expired cursor should fall back to a snapshot: %+v %v", res, err)
	}

	bad := *r.client
	bad.Key = "tp_live_nope"
	if _, err := bad.Sync(ctx, r.local, nil); err == nil || !strings.Contains(err.Error(), "unknown license key") {
		t.Fatalf("a wrong key: %v", err)
	}
}

func TestEmbedEndpointAndLocalSemanticSearch(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	r.crawl(t, job("1", "Backend Engineer"), job("2", "Data Scientist"))
	if _, err := r.server.EmbedPending(ctx, 10); err != nil {
		t.Fatal(err)
	}
	if _, err := r.server.BuildSnapshot(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := r.client.Sync(ctx, r.local, nil); err != nil {
		t.Fatal(err)
	}
	vec, model, err := r.client.Embed(ctx, "data analysis jobs")
	if err != nil || model != "fake-v1" {
		t.Fatalf("embed: %v %v", model, err)
	}
	got, err := r.local.SearchJobs(ctx, store.SearchParams{Mode: "semantic", QueryVector: vec, VectorModel: model})
	if err != nil || len(got) == 0 || got[0].Title != "Data Scientist" {
		t.Fatalf("semantic search on synced vectors: %+v %v", got, err)
	}
	if _, _, err := r.client.Embed(ctx, strings.Repeat("cv text ", 200)); err == nil || !strings.Contains(err.Error(), "not a CV") {
		t.Fatalf("long text must be refused: %v", err)
	}
}
