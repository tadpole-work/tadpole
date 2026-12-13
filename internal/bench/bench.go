package bench

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"time"

	"tadpole.work/tadpole/internal/crawl"
	"tadpole.work/tadpole/internal/fetch"
	"tadpole.work/tadpole/internal/metrics"
	"tadpole.work/tadpole/internal/ratelimit"
	"tadpole.work/tadpole/internal/source"
	"tadpole.work/tadpole/internal/store"
)

type Config struct {
	Server      ServerConfig
	Boards      int
	Concurrency []int
	HostRPS     float64
	TempDir     string
}

type Result struct {
	Concurrency       int           `json:"concurrency"`
	Boards            int           `json:"boards"`
	JobsStored        int           `json:"jobsStored"`
	FirstPass         time.Duration `json:"firstPass"`
	SecondPass        time.Duration `json:"secondPass"`
	BoardsPerSecond   float64       `json:"boardsPerSecond"`
	JobsPerSecond     float64       `json:"jobsPerSecond"`
	RequestP50        time.Duration `json:"requestP50"`
	RequestP95        time.Duration `json:"requestP95"`
	RequestP99        time.Duration `json:"requestP99"`
	Requests          int           `json:"requests"`
	FailedBoards      int           `json:"failedBoards"`
	NotModifiedSecond float64       `json:"notModifiedSecondPass"`
	PeakHeapMB        float64       `json:"peakHeapMB"`
}

func Offline(ctx context.Context, cfg Config) ([]Result, error) {
	srv := NewGreenhouseServer(cfg.Server)
	defer srv.Close()
	var results []Result
	for _, n := range cfg.Concurrency {
		r, err := runLevel(ctx, cfg, srv.URL, n)
		if err != nil {
			return results, err
		}
		results = append(results, r)
	}
	return results, nil
}

func runLevel(ctx context.Context, cfg Config, baseURL string, concurrency int) (Result, error) {
	dir := filepath.Join(cfg.TempDir, fmt.Sprintf("c%d", concurrency))
	st, err := store.Open(ctx, filepath.Join(dir, "bench.db"))
	if err != nil {
		return Result{}, err
	}
	defer st.Close()
	seeds := make([]store.Seed, cfg.Boards)
	for i := range seeds {
		slug := fmt.Sprintf("bench-%04d", i)
		seeds[i] = store.Seed{Name: slug, ATS: "greenhouse", BoardSlug: slug}
	}
	if _, err := st.AddCompanies(ctx, seeds); err != nil {
		return Result{}, err
	}

	timings := &requestTimings{}
	client := fetch.New()
	client.HTTP.Transport = timings.wrap(http.DefaultTransport)
	c := &crawl.Crawler{
		Store:       st,
		Sources:     source.Registry{"greenhouse": source.Greenhouse{Client: client, BaseURL: baseURL}},
		Limiter:     ratelimit.New(cfg.HostRPS, max(1, int(cfg.HostRPS))),
		Concurrency: concurrency,
		Owner:       "bench",
		Log:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		Metrics:     metrics.New(),
	}
	peak := watchHeap()
	start := time.Now()
	first, err := c.Run(ctx, "manual", nil)
	firstPass := time.Since(start)
	if err != nil {
		return Result{}, err
	}
	start = time.Now()
	second, err := c.Run(ctx, "manual", nil)
	secondPass := time.Since(start)
	if err != nil {
		return Result{}, err
	}
	counts, err := st.Counts(ctx)
	if err != nil {
		return Result{}, err
	}
	p50, p95, p99, n := timings.percentiles()
	return Result{
		Concurrency:       concurrency,
		Boards:            cfg.Boards,
		JobsStored:        counts.OpenJobs,
		FirstPass:         firstPass,
		SecondPass:        secondPass,
		BoardsPerSecond:   float64(first.Companies) / firstPass.Seconds(),
		JobsPerSecond:     float64(first.JobsNew) / firstPass.Seconds(),
		RequestP50:        p50,
		RequestP95:        p95,
		RequestP99:        p99,
		Requests:          n,
		FailedBoards:      first.Errors,
		NotModifiedSecond: float64(second.NotModified) / float64(max(second.Companies, 1)),
		PeakHeapMB:        peak(),
	}, nil
}

type requestTimings struct {
	mu        sync.Mutex
	durations []time.Duration
}

type timedTransport struct {
	next    http.RoundTripper
	timings *requestTimings
}

func (r *requestTimings) wrap(next http.RoundTripper) http.RoundTripper {
	return timedTransport{next: next, timings: r}
}

func (t timedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	start := time.Now()
	res, err := t.next.RoundTrip(req)
	t.timings.mu.Lock()
	t.timings.durations = append(t.timings.durations, time.Since(start))
	t.timings.mu.Unlock()
	return res, err
}

func (r *requestTimings) percentiles() (p50, p95, p99 time.Duration, n int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	d := slices.Clone(r.durations)
	slices.Sort(d)
	at := func(q float64) time.Duration {
		if len(d) == 0 {
			return 0
		}
		return d[min(len(d)-1, int(q*float64(len(d))))]
	}
	return at(0.50), at(0.95), at(0.99), len(d)
}

func watchHeap() func() float64 {
	var mu sync.Mutex
	var peak uint64
	done := make(chan struct{})
	sample := func() {
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		mu.Lock()
		peak = max(peak, m.HeapInuse)
		mu.Unlock()
	}
	go func() {
		t := time.NewTicker(50 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				sample()
			}
		}
	}()
	return func() float64 {
		close(done)
		sample()
		mu.Lock()
		defer mu.Unlock()
		return float64(peak) / (1 << 20)
	}
}
