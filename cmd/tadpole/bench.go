package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"text/tabwriter"
	"time"

	"tadpole.work/tadpole/internal/bench"
	"tadpole.work/tadpole/internal/config"
	"tadpole.work/tadpole/internal/crawl"
	"tadpole.work/tadpole/internal/metrics"
	"tadpole.work/tadpole/internal/store"
	"tadpole.work/tadpole/seeds"
)

func runBench(ctx context.Context, e *env, args []string) error {
	fs := e.flags("bench", "[flags]")
	online := fs.Bool("online", false, "crawl the real community seed list instead of a local fake server")
	boards := fs.Int("boards", 200, "offline: number of fake boards")
	jobsPerBoard := fs.Int("jobs-per-board", 50, "offline: postings per fake board")
	levels := fs.String("concurrency", "1,4,16,64", "comma-separated concurrency levels")
	hostRPS := fs.Float64("host-rps", 1000, "offline: per-host request budget (the default isolates the engine)")
	p50 := fs.Duration("latency-p50", 120*time.Millisecond, "offline: median response latency")
	p99 := fs.Duration("latency-p99", 900*time.Millisecond, "offline: 99th percentile response latency")
	errorRate := fs.Float64("error-rate", 0.02, "offline: share of requests answered with 503")
	throttleRate := fs.Float64("throttle-rate", 0.005, "offline: share of requests answered with 429")
	asJSON := fs.Bool("json", false, "print results as JSON")
	if _, err := parseInterleaved(fs, args); err != nil {
		return err
	}
	concurrency, err := intList(*levels)
	if err != nil {
		return fmt.Errorf("--concurrency: %w", err)
	}
	tmp, err := os.MkdirTemp("", "tadpole-bench-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	if *online {
		return benchOnline(ctx, e, tmp, concurrency, *asJSON)
	}
	fmt.Fprintf(e.stderr, "offline: %d boards x %d postings, latency p50 %s p99 %s, %.1f%% 503, %.1f%% 429\n",
		*boards, *jobsPerBoard, *p50, *p99, *errorRate*100, *throttleRate*100)
	results, err := bench.Offline(ctx, bench.Config{
		Server: bench.ServerConfig{
			JobsPerBoard: *jobsPerBoard, LatencyP50: *p50, LatencyP99: *p99,
			ErrorRate: *errorRate, ThrottleRate: *throttleRate, ThrottleAfter: time.Second, Seed: 42,
		},
		Boards: *boards, Concurrency: concurrency, HostRPS: *hostRPS, TempDir: tmp,
	})
	if err != nil {
		return err
	}
	if *asJSON {
		return json.NewEncoder(e.stdout).Encode(results)
	}
	w := tabwriter.NewWriter(e.stdout, 0, 2, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintln(w, "CONC\tFIRST PASS\tBOARDS/S\tJOBS/S\tP50\tP95\tP99\tFAILED\t304 ON 2ND\t2ND PASS\tPEAK HEAP\t")
	for _, r := range results {
		fmt.Fprintf(w, "%d\t%s\t%.1f\t%.0f\t%s\t%s\t%s\t%d\t%.0f%%\t%s\t%.0f MB\t\n", r.Concurrency,
			r.FirstPass.Round(time.Millisecond), r.BoardsPerSecond, r.JobsPerSecond,
			r.RequestP50.Round(time.Millisecond), r.RequestP95.Round(time.Millisecond), r.RequestP99.Round(time.Millisecond),
			r.FailedBoards, r.NotModifiedSecond*100, r.SecondPass.Round(time.Millisecond), r.PeakHeapMB)
	}
	return w.Flush()
}

type onlineResult struct {
	Concurrency int           `json:"concurrency"`
	Boards      int           `json:"boards"`
	Jobs        int           `json:"jobs"`
	FirstPass   time.Duration `json:"firstPass"`
	SecondPass  time.Duration `json:"secondPass"`
	Failed      int           `json:"failedBoards"`
	NotModified float64       `json:"notModifiedSecondPass"`
}

func benchOnline(ctx context.Context, e *env, tmp string, concurrency []int, asJSON bool) error {
	cfg, err := config.LoadCrawl(e.getenv)
	if err != nil {
		return err
	}
	community, err := seeds.Community()
	if err != nil {
		return err
	}
	var results []onlineResult
	for _, n := range concurrency {
		st, err := store.Open(ctx, fmt.Sprintf("%s/online-%d.db", tmp, n))
		if err != nil {
			return err
		}
		if _, err := st.AddCompanies(ctx, community); err != nil {
			st.Close()
			return err
		}
		net := newNetwork(cfg)
		c := &crawl.Crawler{Store: st, Sources: net.sources, Limiter: net.limiter, Breaker: net.breaker,
			Concurrency: n, Owner: leaseOwner(), Log: e.logger(false), Metrics: metrics.New()}
		start := time.Now()
		first, err := c.Run(ctx, "manual", nil)
		firstPass := time.Since(start)
		if err != nil {
			st.Close()
			return err
		}
		start = time.Now()
		second, err := c.Run(ctx, "manual", nil)
		secondPass := time.Since(start)
		st.Close()
		if err != nil {
			return err
		}
		results = append(results, onlineResult{Concurrency: n, Boards: first.Companies, Jobs: first.JobsNew,
			FirstPass: firstPass, SecondPass: secondPass, Failed: first.Errors,
			NotModified: float64(second.NotModified) / float64(max(second.Companies, 1))})
		fmt.Fprintf(e.stderr, "concurrency %d done\n", n)
	}
	if asJSON {
		return json.NewEncoder(e.stdout).Encode(results)
	}
	w := tabwriter.NewWriter(e.stdout, 0, 2, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintln(w, "CONC\tBOARDS\tJOBS\tFIRST PASS\tFAILED\t304 ON 2ND\t2ND PASS\t")
	for _, r := range results {
		fmt.Fprintf(w, "%d\t%d\t%d\t%s\t%d\t%.0f%%\t%s\t\n", r.Concurrency, r.Boards, r.Jobs,
			r.FirstPass.Round(time.Millisecond), r.Failed, r.NotModified*100, r.SecondPass.Round(time.Millisecond))
	}
	return w.Flush()
}

func intList(s string) ([]int, error) {
	var out []int
	for _, v := range list(s) {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return nil, fmt.Errorf("%q is not a positive integer", v)
		}
		out = append(out, n)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no levels given")
	}
	return out, nil
}
