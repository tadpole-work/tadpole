package main

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"tadpole.work/tadpole/pkg/normalize"
	"tadpole.work/tadpole/pkg/store"
)

func runSearch(ctx context.Context, e *env, args []string) error {
	fs := e.flags("search", "[query] [flags]")
	loc := fs.String("loc", "", "city or region, e.g. london or \"new york\"")
	country := fs.String("country", "", "comma-separated ISO country codes, e.g. GB,US")
	remote := fs.Bool("remote", false, "remote roles only")
	types := fs.String("type", "", "comma-separated opportunity types, e.g. summer_internship,graduate_scheme")
	seniority := fs.String("seniority", "", "comma-separated: intern, entry, mid, senior, lead, executive, unspecified")
	function := fs.String("function", "", "comma-separated, e.g. engineering,data")
	workplace := fs.String("workplace", "", "comma-separated: onsite, hybrid, remote")
	company := fs.String("company", "", "comma-separated company ids or board slugs")
	since := fs.String("since", "", "posted within, e.g. 24h, 7d, 2w")
	closesWithin := fs.String("closes-within", "", "closing date within, e.g. 14d")
	salaryMin := fs.Int64("salary-min", 0, "minimum salary in major units, e.g. 40000")
	currency := fs.String("currency", "", "salary currency for --salary-min: GBP, USD or CAD")
	limit := fs.Int("limit", 20, "results to show (at most 50)")
	asJSON := fs.Bool("json", false, "print results as JSON")
	mode := fs.String("mode", "", "keyword, semantic or hybrid (default hybrid when the feed's vectors are synced)")
	positional, err := parseInterleaved(fs, args)
	if err != nil {
		return err
	}

	p := store.SearchParams{
		Query: strings.Join(positional, " "), RemoteOnly: *remote, Limit: *limit,
		Countries: upperList(*country), Types: list(*types), Seniorities: list(*seniority),
		Functions: list(*function), Workplaces: list(*workplace),
		SalaryMinMinor: *salaryMin * 100, Currency: strings.ToUpper(*currency),
	}
	if *loc != "" {
		parsed := normalize.ParseLocations([]string{*loc})
		if len(parsed.PlaceIDs) == 0 {
			return fmt.Errorf("unknown location %q; try a city such as london, or use --country", *loc)
		}
		p.PlaceIDs = parsed.PlaceIDs
	}
	now := time.Now()
	if *since != "" {
		d, err := parseAge(*since)
		if err != nil {
			return fmt.Errorf("--since: %w", err)
		}
		t := now.Add(-d)
		p.PostedSince = &t
	}
	if *closesWithin != "" {
		d, err := parseAge(*closesWithin)
		if err != nil {
			return fmt.Errorf("--closes-within: %w", err)
		}
		t := now.Add(d)
		p.ClosesBefore = &t
	}

	st, err := e.openStore(ctx)
	if err != nil {
		return err
	}
	defer st.Close()
	if p.CompanyIDs, err = resolveCompanies(ctx, st, *company); err != nil {
		return err
	}
	home, err := e.home()
	if err != nil {
		return err
	}
	var degraded string
	if p.Mode, p.QueryVector, p.VectorModel, degraded = semanticQuery(ctx, e, st, home, *mode, p.Query); degraded != "" {
		fmt.Fprintln(e.stderr, "semantic search unavailable, using keyword search:", degraded)
	}
	jobs, err := st.SearchJobs(ctx, p)
	if err != nil {
		return err
	}
	if *asJSON {
		return json.NewEncoder(e.stdout).Encode(nonNilJobs(jobs))
	}
	if len(jobs) == 0 {
		fmt.Fprintln(e.stdout, "no matching open jobs (run tadpole crawl first if the database is empty)")
		return nil
	}
	w := tabwriter.NewWriter(e.stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(w, "TITLE\tCOMPANY\tLOCATION\tPOSTED\tCLOSES\tID")
	for _, j := range jobs {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", truncate(j.Title, 48), truncate(j.Company, 20),
			truncate(strings.Join(j.Locations, "; "), 28), day(j.PostedAt), day(j.ClosesAt), j.ID)
	}
	return w.Flush()
}

var agePattern = regexp.MustCompile(`^(\d+)([hdw])$`)

func parseAge(s string) (time.Duration, error) {
	m := agePattern.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0, fmt.Errorf("%q is not a duration like 24h, 7d or 2w", s)
	}
	n, _ := strconv.Atoi(m[1])
	unit := map[string]time.Duration{"h": time.Hour, "d": 24 * time.Hour, "w": 7 * 24 * time.Hour}[m[2]]
	return time.Duration(n) * unit, nil
}

func list(s string) []string {
	var out []string
	for _, v := range strings.Split(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func upperList(s string) []string {
	out := list(s)
	for i := range out {
		out[i] = strings.ToUpper(out[i])
	}
	return out
}

func day(t *time.Time) string {
	if t == nil {
		return "-"
	}
	return t.Format("2006-01-02")
}

func nonNilJobs(jobs []store.JobSummary) []store.JobSummary {
	if jobs == nil {
		return []store.JobSummary{}
	}
	return jobs
}

func semanticQuery(ctx context.Context, e *env, st *store.Store, home, mode, query string) (string, []byte, string, string) {
	models, err := st.VectorModels(ctx)
	if err != nil || len(models) == 0 || strings.TrimSpace(query) == "" {
		if mode == "semantic" || mode == "hybrid" {
			return "keyword", nil, "", "no synced vectors; semantic search comes with the hosted feed (tadpole sync)"
		}
		return "keyword", nil, "", ""
	}
	if mode == "" {
		mode = "hybrid"
	}
	if mode == "keyword" {
		return mode, nil, "", ""
	}
	client, err := feedClient(e, home)
	if err != nil {
		return "keyword", nil, "", err.Error()
	}
	vec, model, err := client.Embed(ctx, query)
	if err != nil {
		return "keyword", nil, "", err.Error()
	}
	if _, ok := models[model]; !ok {
		return "keyword", nil, "", "the local vectors are from another model; run tadpole sync"
	}
	return mode, vec, model, ""
}
