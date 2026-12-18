package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"tadpole.work/tadpole/pkg/config"
	"tadpole.work/tadpole/pkg/crawl"
	"tadpole.work/tadpole/pkg/discover"
	"tadpole.work/tadpole/pkg/store"
)

func runDiscover(ctx context.Context, e *env, args []string) error {
	fs := e.flags("discover", "<careers-url|board-slug> [flags]")
	name := fs.String("name", "", "employer name (default: from the board slug)")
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
	sources := crawl.NewSources(cfg)
	found, err := discover.DiscoverWith(ctx, sources, crawl.WorkdayClient(cfg), positional[0])
	if errors.Is(err, discover.ErrNotFound) {
		return fmt.Errorf("%w; tadpole supports Greenhouse, Lever, Ashby, Workday, Workable, SmartRecruiters, Teamtailor, Recruitee, Personio, iCIMS, SuccessFactors, Oracle Recruiting, Eightfold, Oleeo, Phenom and Avature boards, and the Apple and Amazon jobs sites", err)
	}
	if err != nil {
		return err
	}
	st, err := e.openStore(ctx)
	if err != nil {
		return err
	}
	defer st.Close()
	who, err := discover.Identify(ctx, sources, found.Board)
	if err != nil {
		e.logger(false).Warn("employer not identified", "err", err)
	}
	employer := *name
	if employer == "" {
		employer = who.Name
	}
	if employer == "" {
		employer = nameFromSlug(found.BoardSlug)
	}
	added, err := st.AddCompanies(ctx, []store.Seed{{Name: employer, ATS: found.ATS, BoardSlug: found.BoardSlug, Domain: who.Domain, Origin: store.OriginUser}})
	if err != nil {
		return err
	}
	id := store.CompanyID(found.ATS, found.BoardSlug)
	if added == 0 {
		fmt.Fprintf(e.stdout, "%s (%s %s) is already tracked as %s\n", employer, found.ATS, found.BoardSlug, id)
		return nil
	}
	fmt.Fprintf(e.stdout, "added %s: %s board %q with %d open postings (%s)\n", employer, found.ATS, found.BoardSlug, found.Jobs, id)
	if found.Guessed {
		fmt.Fprintf(e.stdout, "the careers page didn't link to a board, so this was matched by name: check it is the right employer\n")
	}
	fmt.Fprintf(e.stdout, "crawl it now with: tadpole crawl --company %s\n", found.BoardSlug)
	return nil
}

func nameFromSlug(slug string) string {
	tenant, _, _ := strings.Cut(slug, "/")
	if strings.Contains(tenant, ".") {
		tenant = discover.HostName(tenant)
	}
	words := strings.FieldsFunc(tenant, func(r rune) bool { return r == '-' || r == '_' || r == '.' })
	for i, w := range words {
		r := []rune(w)
		r[0] = unicode.ToUpper(r[0])
		words[i] = string(r)
	}
	return strings.Join(words, " ")
}
