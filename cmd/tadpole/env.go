package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"time"

	"tadpole.work/tadpole/internal/breaker"
	"tadpole.work/tadpole/internal/config"
	"tadpole.work/tadpole/internal/fetch"
	"tadpole.work/tadpole/internal/normalize"
	"tadpole.work/tadpole/internal/ratelimit"
	"tadpole.work/tadpole/internal/source"
	"tadpole.work/tadpole/internal/store"
	"tadpole.work/tadpole/seeds"
)

type env struct {
	stdout io.Writer
	stderr io.Writer
	getenv config.Getenv
}

func newEnv(stdout, stderr io.Writer, getenv config.Getenv) *env {
	return &env{stdout: stdout, stderr: stderr, getenv: getenv}
}

func (e *env) flags(name, synopsis string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(e.stderr)
	fs.Usage = func() {
		fmt.Fprintf(e.stderr, "Usage: tadpole %s %s\n\n", name, synopsis)
		fs.PrintDefaults()
	}
	return fs
}

func (e *env) home() (string, error) {
	return config.Home(e.getenv)
}

func (e *env) openStore(ctx context.Context) (*store.Store, error) {
	home, err := e.home()
	if err != nil {
		return nil, err
	}
	return store.Open(ctx, config.DBPath(home))
}

func (e *env) logger(verbose bool) *slog.Logger {
	level := slog.LevelWarn
	if verbose {
		level = slog.LevelInfo
	}
	return slog.New(slog.NewTextHandler(e.stderr, &slog.HandlerOptions{Level: level}))
}

type network struct {
	sources source.Registry
	limiter *ratelimit.HostLimiter
	breaker *breaker.Breaker
}

const (
	breakerThreshold = 3
	breakerCooldown  = 5 * time.Minute
)

func newNetwork(c config.Crawl) network {
	limiter := ratelimit.New(c.HostRPS, 4)
	workdayBudget := ratelimit.New(c.WorkdayRPS, 1)
	workdayWait := func(ctx context.Context, host string) error {
		if err := workdayBudget.Wait(ctx, ratelimit.Cluster(host)); err != nil {
			return err
		}
		return limiter.Wait(ctx, host)
	}
	return network{
		sources: source.NewRegistry(fetch.New(), workdayWait, workdayDetailWorthFetching),
		limiter: limiter,
		breaker: breaker.New(breakerThreshold, breakerCooldown),
	}
}

func workdayDetailWorthFetching(title string) bool {
	return normalize.Classify(title, "").Type != "not_early_careers"
}

func seedIfEmpty(ctx context.Context, st *store.Store) (int, error) {
	counts, err := st.Counts(ctx)
	if err != nil || counts.Companies > 0 {
		return 0, err
	}
	community, err := seeds.Community()
	if err != nil {
		return 0, err
	}
	return st.AddCompanies(ctx, community)
}

func leaseOwner() string {
	host, err := os.Hostname()
	if err != nil {
		host = "unknown"
	}
	return fmt.Sprintf("%s:%d", host, os.Getpid())
}
