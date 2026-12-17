package main

import (
	"context"
	"encoding/json"
	"fmt"
	"text/tabwriter"
	"time"

	"tadpole.work/tadpole/pkg/insights"
	"tadpole.work/tadpole/pkg/store"
)

func runInsights(ctx context.Context, e *env, args []string) error {
	if len(args) == 0 || (args[0] != "backtest" && args[0] != "salaries") {
		fmt.Fprintln(e.stderr, "usage: tadpole insights backtest|salaries [flags]")
		return errUsage
	}
	fs := e.flags("insights "+args[0], "[flags]")
	dbPath := fs.String("db", "", "database path or Postgres URL (default: the local database)")
	asJSON := fs.Bool("json", false, "print as JSON")
	date := fs.String("date", string(insights.FirstSeen), "backtest: date openings by first_seen or posted")
	worst := fs.Int("worst", 10, "backtest: list this many of the worst predictions")
	days := fs.Int("days", 365, "salaries: only postings first seen in the last this many days")
	minN := fs.Int("min", insights.MinSample, "salaries: hide cells with fewer postings than this")
	if _, err := parseInterleaved(fs, args[1:]); err != nil {
		return err
	}
	var st *store.Store
	var err error
	if *dbPath != "" {
		st, err = store.Open(ctx, *dbPath)
	} else {
		st, err = e.openStore(ctx)
	}
	if err != nil {
		return err
	}
	defer st.Close()
	if args[0] == "salaries" {
		return salaries(ctx, e, st, *days, *minN, *asJSON)
	}
	if *date != string(insights.FirstSeen) && *date != string(insights.Posted) {
		return fmt.Errorf("--date must be first_seen or posted, not %q", *date)
	}
	return backtest(ctx, e, st, insights.DateSource(*date), *worst, *asJSON)
}

func backtest(ctx context.Context, e *env, st *store.Store, date insights.DateSource, worst int, asJSON bool) error {
	progs, err := insights.LoadProgrammes(ctx, st.Reader(), insights.LoadOptions{Date: date})
	if err != nil {
		return err
	}
	r := insights.Backtest(progs)
	if asJSON {
		return json.NewEncoder(e.stdout).Encode(r)
	}
	fmt.Fprintf(e.stdout, "programmes: %d, with earlier history to test: %d\n", len(progs), r.Programmes)
	if r.Cases == 0 {
		fmt.Fprintln(e.stdout, "no openings with at least one earlier uncensored opening: the database has no multi-year history to backtest")
		return nil
	}
	fmt.Fprintf(e.stdout, "openings predicted: %d, within %d days: %d (%.1f%%), median error %.1f days\n",
		r.Cases, int(insights.Tolerance.Hours()/24), r.Within, 100*r.Share, r.MedianError.Hours()/24)
	if worst > len(r.Details) {
		worst = len(r.Details)
	}
	if worst <= 0 {
		return nil
	}
	w := tabwriter.NewWriter(e.stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(w, "\nCOMPANY\tTITLE\tPREDICTED\tACTUAL\tERROR (DAYS)")
	for _, c := range r.Details[:worst] {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%.0f\n", truncate(c.Company, 24), truncate(c.Title, 40),
			c.Predicted.Format(time.DateOnly), c.Actual.Format(time.DateOnly), c.Error.Hours()/24)
	}
	return w.Flush()
}

func salaries(ctx context.Context, e *env, st *store.Store, days, minN int, asJSON bool) error {
	ps, err := insights.LoadSalaryPostings(ctx, st.Reader(), time.Now().AddDate(0, 0, -days))
	if err != nil {
		return err
	}
	cells := insights.Cells(ps, minN)
	if asJSON {
		return json.NewEncoder(e.stdout).Encode(cells)
	}
	w := tabwriter.NewWriter(e.stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(w, "FUNCTION\tLEVEL\tCOUNTRY\tMEDIAN A YEAR\tN\tFIRST SEEN")
	for _, c := range cells {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s %d\t%d\t%s to %s\n", c.Function, c.Level, c.Country, c.Currency, c.MedianMinor/100, c.N,
			c.From.Format(time.DateOnly), c.To.Format(time.DateOnly))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "%d salaried postings, %d cells with at least %d postings\n", len(ps), len(cells), minN)
	return nil
}
