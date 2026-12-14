package crawl

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"tadpole.work/tadpole/pkg/breaker"
	"tadpole.work/tadpole/pkg/config"
	"tadpole.work/tadpole/pkg/fetch"
	"tadpole.work/tadpole/pkg/metrics"
	"tadpole.work/tadpole/pkg/normalize"
	"tadpole.work/tadpole/pkg/ratelimit"
	"tadpole.work/tadpole/pkg/source"
	"tadpole.work/tadpole/pkg/store"
)

const (
	hostBurst        = 4
	breakerThreshold = 3
	breakerCooldown  = 5 * time.Minute
)

func New(st *store.Store, c config.Crawl, log *slog.Logger) *Crawler {
	limiter := ratelimit.New(c.HostRPS, hostBurst)
	return &Crawler{
		Store: st, Sources: sources(c, limiter), Limiter: limiter, Breaker: breaker.New(breakerThreshold, breakerCooldown),
		Concurrency: c.Concurrency, Interval: c.Interval, Owner: leaseOwner(), Log: log, Metrics: metrics.New(),
	}
}

func NewSources(c config.Crawl) source.Registry {
	return sources(c, ratelimit.New(c.HostRPS, hostBurst))
}

func sources(c config.Crawl, limiter *ratelimit.HostLimiter) source.Registry {
	workdayBudget := ratelimit.New(c.WorkdayRPS, 1)
	workdayWait := func(ctx context.Context, host string) error {
		if err := workdayBudget.Wait(ctx, ratelimit.Cluster(host)); err != nil {
			return err
		}
		return limiter.Wait(ctx, host)
	}
	return source.NewRegistry(fetch.NewPublic(), workdayWait, isEarlyCareers)
}

func isEarlyCareers(title string) bool {
	return normalize.Classify(title, "").Type != "not_early_careers"
}

func leaseOwner() string {
	host, err := os.Hostname()
	if err != nil {
		host = "unknown"
	}
	return fmt.Sprintf("%s:%d", host, os.Getpid())
}
