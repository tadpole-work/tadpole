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
	"tadpole.work/tadpole/pkg/render"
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
	cr := &Crawler{
		Store: st, Limiter: limiter, Breaker: breaker.New(breakerThreshold, breakerCooldown),
		Concurrency: c.Concurrency, Interval: c.Interval, Owner: leaseOwner(), Log: log, Metrics: metrics.New(),
	}
	cr.Sources = sources(c, limiter, cr.wantDetail)
	return cr
}

func (c *Crawler) wantDetail(title, location string) bool {
	return isEarlyCareers(title, location) || (c.WantDetail != nil && c.WantDetail(title, location))
}

func NewSources(c config.Crawl) source.Registry {
	return sources(c, ratelimit.New(c.HostRPS, hostBurst), isEarlyCareers)
}

func sources(c config.Crawl, limiter *ratelimit.HostLimiter, wantDetail func(title, location string) bool) source.Registry {
	workdayBudget := ratelimit.New(c.WorkdayRPS, 1)
	workdayWait := func(ctx context.Context, host string) error {
		if err := workdayBudget.Wait(ctx, "myworkdayjobs.com"); err != nil {
			return err
		}
		return limiter.Wait(ctx, host)
	}
	reg := source.WithHostWait(source.NewRegistryWithWorkday(fetch.NewPublic(), WorkdayClient(c), workdayWait, wantDetail), limiter.Wait)
	generic := source.NewGeneric(limiter.Wait, wantDetail)
	if c.ChromeURL != "" {
		generic.Render = render.Chrome{URL: c.ChromeURL, UserAgent: fetch.UserAgent}
	}
	reg[source.GenericATS] = generic
	return reg
}

var NewWorkdayClient = func(c config.Crawl) *fetch.Client { return fetch.NewPublic() }

func WorkdayClient(c config.Crawl) *fetch.Client {
	if NewWorkdayClient == nil {
		return fetch.NewPublic()
	}
	return NewWorkdayClient(c)
}

func isEarlyCareers(title, _ string) bool {
	return normalize.Classify(title, "").Type != "not_early_careers"
}

func leaseOwner() string {
	host, err := os.Hostname()
	if err != nil {
		host = "unknown"
	}
	return fmt.Sprintf("%s:%d", host, os.Getpid())
}
