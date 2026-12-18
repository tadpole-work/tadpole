package main

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/sync/errgroup"

	"tadpole.work/tadpole/pkg/config"
	"tadpole.work/tadpole/pkg/crawl"
	"tadpole.work/tadpole/pkg/discover"
	"tadpole.work/tadpole/pkg/fetch"
	"tadpole.work/tadpole/pkg/store"
)

func runHarvest(ctx context.Context, e *env, args []string) error {
	fs := e.flags("harvest", "<"+strings.Join(discover.HarvestPlatforms(), "|")+"> [flags]")
	out := fs.String("out", "", "write the seed CSV here instead of stdout")
	check := fs.Bool("verify", true, "keep only boards that answer with open jobs")
	limit := fs.Int("limit", 0, "stop after this many new boards (0 = all)")
	crawls := fs.Int("crawls", 6, "how many of the newest Common Crawl snapshots to merge")
	snapshot := fs.String("crawl", "", "read this one snapshot instead, e.g. CC-MAIN-2026-47")
	positional, err := parseInterleaved(fs, args)
	if err != nil {
		return err
	}
	if len(positional) != 1 {
		fs.Usage()
		return errUsage
	}
	cfg, err := config.LoadCrawl(e.getenv)
	if err != nil {
		return err
	}
	st, err := e.openStore(ctx)
	if err != nil {
		return err
	}
	defer st.Close()
	companies, err := st.ListCompanies(ctx)
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for _, c := range companies {
		known[store.CompanyID(c.ATS, strings.ToLower(c.BoardSlug))] = true
	}

	boards, skipped, err := discover.Harvester{Client: fetch.NewPublic(), Crawl: *snapshot, Crawls: *crawls}.Boards(ctx, positional[0])
	if err != nil {
		return err
	}
	for _, err := range skipped {
		fmt.Fprintf(e.stderr, "incomplete, could not read from Common Crawl: %v\n", err)
	}
	seen := len(boards)
	fresh := boards[:0]
	for _, b := range boards {
		if !known[store.CompanyID(b.ATS, strings.ToLower(b.BoardSlug))] {
			fresh = append(fresh, b)
		}
	}
	tracked := seen - len(fresh)
	if *limit > 0 && len(fresh) > *limit {
		fresh = fresh[:*limit]
	}
	fmt.Fprintf(e.stderr, "Common Crawl lists %d %s boards, %d already tracked; checking %d\n", seen, positional[0], tracked, len(fresh))

	dst := e.stdout
	if *out != "" {
		f, err := os.Create(*out)
		if err != nil {
			return err
		}
		defer f.Close()
		dst = f
	}
	w := csv.NewWriter(dst)
	if err := w.Write([]string{"name", "ats_type", "board_slug", "careers_url", "sectors", "domain", "origin", "jobs"}); err != nil {
		return err
	}
	var mu sync.Mutex
	kept, failed := 0, 0
	write := func(f discover.Found, who discover.Employer) error {
		mu.Lock()
		defer mu.Unlock()
		kept++
		if who.Name == "" {
			who.Name = nameFromSlug(f.BoardSlug)
		}
		jobs := ""
		if *check {
			jobs = strconv.Itoa(f.Jobs)
		}
		if err := w.Write([]string{who.Name, f.ATS, f.BoardSlug, "", "", who.Domain, store.OriginHarvested, jobs}); err != nil {
			return err
		}
		w.Flush()
		return w.Error()
	}

	sources := crawl.NewSources(cfg)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(cfg.Concurrency)
	for _, b := range fresh {
		g.Go(func() error {
			if !*check {
				return write(discover.Found{Board: b}, discover.Employer{})
			}
			found, err := discover.Verify(gctx, sources, b)
			switch {
			case gctx.Err() != nil:
				return gctx.Err()
			case errors.Is(err, discover.ErrNotFound):
				return nil
			case err != nil:
				mu.Lock()
				failed++
				mu.Unlock()
				e.logger(false).Warn("board not checked", "err", err)
				return nil
			}
			who, err := discover.Identify(gctx, sources, b)
			if err != nil {
				e.logger(false).Warn("employer not identified", "err", err)
			}
			return write(found, who)
		})
	}
	if err := g.Wait(); err != nil {
		return err
	}
	fmt.Fprintf(e.stderr, "kept %d boards, dropped %d with no open jobs, %d could not be checked\n", kept, len(fresh)-kept-failed, failed)
	if *out != "" {
		fmt.Fprintf(e.stderr, "track them with: tadpole crawl --seeds %s\n", *out)
	}
	return nil
}
