package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"tadpole.work/tadpole/internal/blob"
	"tadpole.work/tadpole/internal/config"
	"tadpole.work/tadpole/internal/crawl"
	"tadpole.work/tadpole/internal/metrics"
	"tadpole.work/tadpole/internal/store"
	"tadpole.work/tadpole/seeds"
)

const minWatchInterval = time.Hour

func runCrawl(ctx context.Context, e *env, args []string) error {
	fs := e.flags("crawl", "[flags]")
	seedFile := fs.String("seeds", "", "CSV of extra employers to add before crawling (name,ats_type,board_slug,...)")
	companies := fs.String("company", "", "comma-separated company ids or board slugs to crawl now")
	concurrency := fs.Int("concurrency", 0, "companies crawled at once (default from CRAWL_CONCURRENCY, 16)")
	watch := fs.Bool("watch", false, "keep running and crawl again every --interval")
	interval := fs.Duration("interval", 3*time.Hour, "time between crawls of the same company")
	keepRaw := fs.Bool("keep-raw", false, "save raw ATS responses under ~/.tadpole/raw")
	asJSON := fs.Bool("json", false, "print the run summary as JSON")
	verbose := fs.Bool("v", false, "log each failure")
	runID := fs.String("run-id", "", "use this run id (set by the MCP crawl tool)")
	if _, err := parseInterleaved(fs, args); err != nil {
		return err
	}
	if *watch && *interval < minWatchInterval {
		return fmt.Errorf("--interval must be at least %s with --watch", minWatchInterval)
	}

	cfg, err := config.LoadCrawl(e.getenv)
	if err != nil {
		return err
	}
	if *concurrency > 0 {
		cfg.Concurrency = *concurrency
	}
	st, err := e.openStore(ctx)
	if err != nil {
		return err
	}
	defer st.Close()

	if added, err := seedIfEmpty(ctx, st); err != nil {
		return err
	} else if added > 0 {
		fmt.Fprintf(e.stderr, "added %d employers from the community seed list\n", added)
	}
	if *seedFile != "" {
		if err := addSeedFile(ctx, e, st, *seedFile); err != nil {
			return err
		}
	}
	only, err := resolveCompanies(ctx, st, *companies)
	if err != nil {
		return err
	}

	net := newNetwork(cfg)
	c := &crawl.Crawler{
		Store: st, Sources: net.sources, Limiter: net.limiter, Breaker: net.breaker, Concurrency: cfg.Concurrency,
		Interval: *interval, Owner: leaseOwner(), Log: e.logger(*verbose), Metrics: metrics.New(),
		Progress: progressPrinter(e),
	}
	if *keepRaw {
		home, err := e.home()
		if err != nil {
			return err
		}
		c.KeepRaw = blob.FS{Root: config.RawDir(home)}
	}

	for {
		id := *runID
		if id == "" {
			id = crawl.NewRunID()
		}
		*runID = ""
		sum, err := c.RunWithID(ctx, id, "manual", only)
		if err != nil {
			return err
		}
		printSummary(e, sum, *asJSON)
		if !*watch {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(*interval):
		}
	}
}

func addSeedFile(ctx context.Context, e *env, st *store.Store, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	parsed, err := seeds.Parse(f)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	added, err := st.AddCompanies(ctx, parsed)
	if err != nil {
		return err
	}
	fmt.Fprintf(e.stderr, "added %d of %d employers from %s\n", added, len(parsed), path)
	return nil
}

func resolveCompanies(ctx context.Context, st *store.Store, list string) ([]string, error) {
	if strings.TrimSpace(list) == "" {
		return nil, nil
	}
	all, err := st.ListCompanies(ctx)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, want := range strings.Split(list, ",") {
		want = strings.TrimSpace(want)
		found := false
		for _, c := range all {
			if c.ID == want || strings.EqualFold(c.BoardSlug, want) {
				ids = append(ids, c.ID)
				found = true
			}
		}
		if !found {
			return nil, fmt.Errorf("no company with id or board slug %q; add it with tadpole discover", want)
		}
	}
	return ids, nil
}

func progressPrinter(e *env) func(crawl.Progress) {
	return func(p crawl.Progress) {
		fmt.Fprintf(e.stderr, "\r[%d/%d] %-40s", p.Done, p.Total, truncate(p.Company+" "+p.Status, 40))
		if p.Done == p.Total {
			fmt.Fprintln(e.stderr)
		}
	}
}

func printSummary(e *env, sum crawl.Summary, asJSON bool) {
	if asJSON {
		_ = json.NewEncoder(e.stdout).Encode(sum)
		return
	}
	if sum.Companies == 0 {
		fmt.Fprintln(e.stdout, "nothing due: every employer was crawled recently (use --company to force one)")
		return
	}
	fmt.Fprintf(e.stdout, "crawled %d employers: %d new jobs, %d updated, %d closed, %d unchanged boards, %d errors\n",
		sum.Companies, sum.JobsNew, sum.JobsUpdated, sum.JobsClosed, sum.NotModified, sum.Errors)
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
