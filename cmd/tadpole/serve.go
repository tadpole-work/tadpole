package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"tadpole.work/tadpole/pkg/config"
	"tadpole.work/tadpole/pkg/crawl"
	"tadpole.work/tadpole/pkg/server"
)

const (
	shutdownGrace   = 30 * time.Second
	healthEvery     = time.Minute
	freshnessWindow = 3 * time.Hour
)

func runServe(ctx context.Context, e *env, args []string) error {
	fs := e.flags("serve", "")
	if _, err := parseInterleaved(fs, args); err != nil {
		return err
	}
	crawlCfg, err := config.LoadCrawl(e.getenv)
	if err != nil {
		return err
	}
	serveCfg, err := config.LoadServe(e.getenv)
	if err != nil {
		return err
	}
	st, err := e.openStore(ctx)
	if err != nil {
		return err
	}
	defer st.Close()
	if _, err := e.seed(ctx, st); err != nil {
		return err
	}

	log := e.logger(true)
	c := crawl.New(st, crawlCfg, log)
	m := c.Metrics
	base := (&server.Server{DB: st, Crawler: c, AdminToken: serveCfg.AdminToken, Version: version,
		Log: log, BaseCtx: ctx, Metrics: m.Registry}).Handler()
	if serveCfg.Scheduled {
		go c.Loop(ctx)
	}
	go every(ctx, healthEvery, func() {
		h, err := st.Health(ctx, freshnessWindow)
		if err != nil {
			return
		}
		m.Freshness.Set(h.Freshness)
		m.LastRunAge.Set(h.LastFinishedAge.Seconds())
		m.FeedChanges.Set(float64(h.ChangelogRows))
	})
	log.Info("listening", "addr", serveCfg.Addr, "version", version)
	srv := &http.Server{Addr: serveCfg.Addr, Handler: base, ReadHeaderTimeout: 5 * time.Second}
	serveErr := make(chan error, 1)
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
	}()
	select {
	case <-ctx.Done():
	case err := <-serveErr:
		return err
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownGrace)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

func every(ctx context.Context, interval time.Duration, fn func()) {
	fn()
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			fn()
		}
	}
}
