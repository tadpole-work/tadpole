package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"strconv"
	"time"

	"tadpole.work/tadpole/internal/config"
	"tadpole.work/tadpole/internal/crawl"
	"tadpole.work/tadpole/internal/embed"
	"tadpole.work/tadpole/internal/feed"
	"tadpole.work/tadpole/internal/license"
	"tadpole.work/tadpole/internal/metrics"
	"tadpole.work/tadpole/internal/server"
	"tadpole.work/tadpole/internal/store"
)

const (
	shutdownGrace    = 30 * time.Second
	minServerSecret  = 32
	snapshotEvery    = time.Hour
	embedEvery       = time.Minute
	housekeepingTick = 24 * time.Hour
	healthEvery      = time.Minute
	freshnessWindow  = 3 * time.Hour
)

type paidConfig struct {
	secret, publicURL, siteURL, stripeKey, webhookKey, resendKey, emailFrom, embedderURL, snapshotDir string
	trustProxy                                                                                        bool
}

func loadPaid(e *env, home string) (paidConfig, bool, error) {
	c := paidConfig{
		secret: e.getenv("TADPOLE_SERVER_SECRET"), publicURL: e.getenv("PUBLIC_URL"), siteURL: e.getenv("SITE_URL"),
		stripeKey: e.getenv("STRIPE_SECRET_KEY"), webhookKey: e.getenv("STRIPE_WEBHOOK_SECRET"),
		resendKey: e.getenv("RESEND_API_KEY"), emailFrom: e.getenv("EMAIL_FROM"), embedderURL: e.getenv("EMBEDDER_URL"),
		snapshotDir: e.getenv("SNAPSHOT_DIR"),
	}
	c.trustProxy, _ = strconv.ParseBool(e.getenv("TRUST_PROXY"))
	if c.secret == "" {
		return c, false, nil
	}
	if len(c.secret) < minServerSecret {
		return c, false, errors.New("TADPOLE_SERVER_SECRET must be at least 32 characters")
	}
	if c.publicURL == "" || c.siteURL == "" {
		return c, false, errors.New("PUBLIC_URL and SITE_URL are required when TADPOLE_SERVER_SECRET is set")
	}
	if c.snapshotDir == "" {
		c.snapshotDir = filepath.Join(home, "snapshots")
	}
	return c, true, nil
}

type logMailer struct{ log *slog.Logger }

func (m logMailer) Send(_ context.Context, to, subject, _ string) error {
	m.log.Warn("RESEND_API_KEY is not set; email not sent", "subject", subject)
	return nil
}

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
	home, err := e.home()
	if err != nil {
		return err
	}
	paid, paidOn, err := loadPaid(e, home)
	if err != nil {
		return err
	}
	st, err := e.openStore(ctx)
	if err != nil {
		return err
	}
	defer st.Close()
	st.RecordChanges(paidOn)
	if _, err := seedIfEmpty(ctx, st); err != nil {
		return err
	}

	log := e.logger(true)
	m := metrics.New()
	net := newNetwork(crawlCfg)
	c := &crawl.Crawler{
		Store: st, Sources: net.sources, Limiter: net.limiter, Breaker: net.breaker, Concurrency: crawlCfg.Concurrency,
		Interval: crawlCfg.Interval, Owner: leaseOwner(), Log: log, Metrics: m,
	}
	base := (&server.Server{DB: st, Crawler: c, AdminToken: serveCfg.AdminToken, Version: version,
		Log: log, BaseCtx: ctx, Metrics: m.Registry}).Handler()
	mux := http.NewServeMux()
	mux.Handle("/", base)
	if paidOn {
		if err := registerPaid(ctx, mux, st, paid, log); err != nil {
			return err
		}
	}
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
	log.Info("listening", "addr", serveCfg.Addr, "version", version, "feed", paidOn)
	srv := &http.Server{Addr: serveCfg.Addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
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

func registerPaid(ctx context.Context, mux *http.ServeMux, st *store.Store, c paidConfig, log *slog.Logger) error {
	auth := &license.Authenticator{Store: st, Secret: c.secret}
	sealer, err := license.NewSealer(c.secret)
	if err != nil {
		return err
	}
	var mailer license.Mailer = logMailer{log: log}
	if c.resendKey != "" {
		mailer = license.Resend{APIKey: c.resendKey, From: c.emailFrom}
	}
	(&license.Server{Store: st, Auth: auth, Sealer: sealer, Stripe: license.Stripe{SecretKey: c.stripeKey},
		WebhookKey: c.webhookKey, Mailer: mailer, SiteURL: c.siteURL, TrustProxy: c.trustProxy, Log: log}).Register(mux)
	feedServer := &feed.Server{Store: st, Auth: auth, SnapshotDir: c.snapshotDir, Secret: c.secret, PublicURL: c.publicURL, Log: log}
	if c.embedderURL != "" {
		feedServer.Embedder = embed.TEI{BaseURL: c.embedderURL}
	}
	feedServer.Register(mux)
	go every(ctx, snapshotEvery, func() {
		if name, err := feedServer.BuildSnapshot(ctx); err != nil {
			log.Error("build snapshot", "err", err)
		} else {
			log.Info("snapshot written", "file", name)
		}
	})
	go every(ctx, embedEvery, func() {
		for ctx.Err() == nil {
			n, err := feedServer.EmbedPending(ctx, 64)
			if err != nil {
				log.Error("embed jobs", "err", err)
				return
			}
			if n == 0 {
				return
			}
		}
	})
	go every(ctx, housekeepingTick, func() {
		if n, err := st.CompactChanges(ctx, feed.ChangelogKeep); err != nil {
			log.Error("compact changelog", "err", err)
		} else if n > 0 {
			log.Info("compacted changelog", "rows", n)
		}
		if err := st.PurgeExpiredTokens(ctx); err != nil {
			log.Error("purge tokens", "err", err)
		}
	})
	return nil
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
