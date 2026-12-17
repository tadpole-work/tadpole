package crawl

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/oklog/ulid/v2"
	"golang.org/x/sync/errgroup"
	"tadpole.work/tadpole/pkg/blob"
	"tadpole.work/tadpole/pkg/breaker"
	"tadpole.work/tadpole/pkg/fetch"
	"tadpole.work/tadpole/pkg/metrics"
	"tadpole.work/tadpole/pkg/normalize"
	"tadpole.work/tadpole/pkg/ratelimit"
	"tadpole.work/tadpole/pkg/source"
	"tadpole.work/tadpole/pkg/store"
)

const (
	leaseDuration = 10 * time.Minute
	maxPerRun     = 10_000
)

type Crawler struct {
	Store       *store.Store
	Sources     source.Registry
	KeepRaw     blob.Store
	Limiter     *ratelimit.HostLimiter
	Breaker     *breaker.Breaker
	Concurrency int
	Interval    time.Duration
	Owner       string
	Log         *slog.Logger
	Metrics     *metrics.Metrics
	Progress    func(Progress)
	WantDetail  func(title, location string) bool
}

type Progress struct {
	Done    int
	Total   int
	Company string
	Status  string
}

type Summary struct {
	RunID       string `json:"runId"`
	Companies   int    `json:"companies"`
	NotModified int    `json:"notModified"`
	Errors      int    `json:"errors"`
	JobsNew     int    `json:"jobsNew"`
	JobsUpdated int    `json:"jobsUpdated"`
	JobsClosed  int    `json:"jobsClosed"`
}

type counters struct {
	done, notModified, failed, jobsNew, jobsUpdated, jobsClosed atomic.Int64
}

func NewRunID() string { return "r_" + strings.ToLower(ulid.Make().String()) }

func (c *Crawler) Run(ctx context.Context, trigger string, onlyIDs []string) (Summary, error) {
	return c.RunWithID(ctx, NewRunID(), trigger, onlyIDs)
}

func (c *Crawler) RunWithID(ctx context.Context, runID, trigger string, onlyIDs []string) (Summary, error) {
	if err := c.Store.CreateRun(ctx, runID, trigger); err != nil {
		return Summary{}, err
	}
	minAge := c.Interval
	if len(onlyIDs) > 0 {
		minAge = 0
	}
	due, err := c.Store.ClaimDue(ctx, store.ClaimParams{
		Owner: c.Owner, MinAge: minAge, Lease: leaseDuration, OnlyIDs: onlyIDs, Limit: maxPerRun,
	})
	if err != nil {
		return Summary{}, err
	}
	if err := c.Store.MarkRunClaimed(ctx, runID, len(due)); err != nil {
		return Summary{}, err
	}

	var n counters
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(max(c.Concurrency, 1))
	for _, co := range due {
		g.Go(func() error {
			status := c.crawlOne(gctx, runID, co, &n)
			if c.Progress != nil {
				c.Progress(Progress{Done: int(n.done.Add(1)), Total: len(due), Company: co.BoardSlug, Status: status})
			}
			return nil
		})
	}
	_ = g.Wait()

	sum := Summary{
		RunID: runID, Companies: len(due), NotModified: int(n.notModified.Load()), Errors: int(n.failed.Load()),
		JobsNew: int(n.jobsNew.Load()), JobsUpdated: int(n.jobsUpdated.Load()), JobsClosed: int(n.jobsClosed.Load()),
	}
	finishCtx, cancel := leaseReleaseContext(ctx)
	defer cancel()
	err = c.Store.FinishRun(finishCtx, store.RunTotals{
		ID: runID, Companies: sum.Companies, NotModified: sum.NotModified, Errors: sum.Errors,
		JobsNew: sum.JobsNew, JobsUpdated: sum.JobsUpdated, JobsClosed: sum.JobsClosed,
	})
	c.Log.Info("crawl run finished", "run", runID, "trigger", trigger, "companies", sum.Companies,
		"not_modified", sum.NotModified, "errors", sum.Errors, "jobs_new", sum.JobsNew,
		"jobs_updated", sum.JobsUpdated, "jobs_closed", sum.JobsClosed)
	return sum, err
}

func (c *Crawler) crawlOne(ctx context.Context, runID string, co store.Claimed, n *counters) string {
	start := time.Now()
	res, err := c.fetch(ctx, co)
	out := store.CrawlOutcome{RunID: runID, CompanyID: co.ID, Status: string(res.Status)}

	if err == nil && res.Status == source.StatusOK {
		out.RawPath, err = c.keepRaw(ctx, co, runID, start, res.Raw)
		if err == nil {
			out.ListedExternalIDs, out.Jobs = c.normalizeAll(co, res.Jobs, start)
		}
	}
	if err != nil {
		out.Status = string(source.StatusError)
		out.Error = err.Error()
		if !errors.Is(err, source.ErrUnsupported) && !errors.Is(err, ErrHostPaused) && !errors.Is(err, fetch.ErrChallenged) {
			c.Log.Warn("crawl failed", "company", co.ID, "ats", co.ATS, "err", err)
		}
	}
	out.HTTPStatus = res.HTTPStatus
	if out.Status != string(source.StatusError) {
		out.ETag = res.ETag
	}
	out.DurationMs = time.Since(start).Milliseconds()

	recordCtx, cancel := leaseReleaseContext(ctx)
	defer cancel()
	stats, err := c.Store.RecordCrawl(recordCtx, out)
	if err != nil {
		c.Log.Error("record crawl result", "company", co.ID, "err", err)
		out.Status = string(source.StatusError)
	}

	switch source.Status(out.Status) {
	case source.StatusNotModified:
		n.notModified.Add(1)
	case source.StatusError, source.StatusNotFound:
		n.failed.Add(1)
	}
	n.jobsNew.Add(int64(stats.New))
	n.jobsUpdated.Add(int64(stats.Updated))
	n.jobsClosed.Add(int64(stats.Closed))
	c.Metrics.Requests.WithLabelValues(co.ATS, out.Status).Inc()
	c.Metrics.CrawlDuration.WithLabelValues(co.ATS).Observe(time.Since(start).Seconds())
	c.Metrics.JobsUpserted.WithLabelValues("new").Add(float64(stats.New))
	c.Metrics.JobsUpserted.WithLabelValues("updated").Add(float64(stats.Updated))
	return out.Status
}

func (c *Crawler) fetch(ctx context.Context, co store.Claimed) (source.Result, error) {
	src, err := c.Sources.Get(co.ATS)
	if err != nil {
		return source.Result{Status: source.StatusError}, err
	}
	host := ratelimit.Cluster(source.BoardHost(src, co.BoardSlug))
	if c.Breaker != nil {
		if until, open := c.Breaker.OpenUntil(host); open {
			return source.Result{Status: source.StatusError}, fmt.Errorf("%w: %s until %s", ErrHostPaused, host, until.Format(time.TimeOnly))
		}
	}
	if err := c.Limiter.Wait(ctx, src.Host()); err != nil {
		return source.Result{Status: source.StatusError}, err
	}
	res, err := src.Fetch(ctx, co.BoardSlug, co.ETag)
	if errors.Is(err, fetch.ErrChallenged) {
		if c.Breaker != nil && c.Breaker.Block(host, blockedPause) {
			c.Log.Warn("host blocks automated access; pausing it", "host", host, "for", blockedPause, "err", err)
		}
		return res, err
	}
	c.recordHostHealth(ctx, host, res, err)
	return res, err
}

const blockedPause = 12 * time.Hour

var ErrHostPaused = errors.New("host paused after repeated failures")

func (c *Crawler) recordHostHealth(ctx context.Context, host string, res source.Result, err error) {
	if c.Breaker == nil || ctx.Err() != nil {
		return
	}
	hostUnhealthy := res.HTTPStatus == http.StatusTooManyRequests || res.HTTPStatus >= http.StatusInternalServerError ||
		(err != nil && res.HTTPStatus == 0)
	if hostUnhealthy {
		c.Breaker.Failed(host, res.RetryAfter)
		return
	}
	c.Breaker.Succeeded(host)
}

func (c *Crawler) keepRaw(ctx context.Context, co store.Claimed, runID string, start time.Time, raw []byte) (string, error) {
	if c.KeepRaw == nil {
		return "", nil
	}
	key := co.ATS + "/" + co.BoardSlug + "/" + start.UTC().Format("2006-01-02") + "/" + runID + ".json.gz"
	gz, err := blob.Gzip(raw)
	if err != nil {
		return "", err
	}
	return key, c.KeepRaw.Put(ctx, key, gz, "application/gzip")
}

func (c *Crawler) normalizeAll(co store.Claimed, raws []source.RawJob, now time.Time) ([]string, []normalize.Job) {
	listed := make([]string, 0, len(raws))
	jobs := make([]normalize.Job, 0, len(raws))
	seen := map[string]bool{}
	for _, r := range raws {
		if r.ExternalID == "" || seen[r.ExternalID] {
			continue
		}
		seen[r.ExternalID] = true
		listed = append(listed, r.ExternalID)
		if r.ListedOnly {
			continue
		}
		j, err := normalize.Normalize(co.ID, r, now)
		if err != nil {
			c.Log.Warn("skipping posting", "company", co.ID, "external_id", r.ExternalID, "err", err)
			continue
		}
		if len(j.CountryCodes) == 0 {
			c.Metrics.JobsUnlocated.Inc()
		}
		jobs = append(jobs, j)
	}
	return listed, jobs
}

func (c *Crawler) Loop(ctx context.Context) {
	t := time.NewTicker(c.Interval)
	defer t.Stop()
	for {
		if _, err := c.Run(ctx, "schedule", nil); err != nil && ctx.Err() == nil {
			c.Log.Error("scheduled crawl", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

const shutdownWriteGrace = 30 * time.Second

func leaseReleaseContext(ctx context.Context) (context.Context, context.CancelFunc) {
	detached, cancel := context.WithCancel(context.WithoutCancel(ctx))
	stop := context.AfterFunc(ctx, func() { time.AfterFunc(shutdownWriteGrace, cancel) })
	return detached, func() {
		stop()
		cancel()
	}
}
