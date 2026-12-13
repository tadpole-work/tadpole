package main

import (
	"context"
	"encoding/json"
	"fmt"
	"text/tabwriter"
)

func runCompanies(ctx context.Context, e *env, args []string) error {
	fs := e.flags("companies", "[flags]")
	asJSON := fs.Bool("json", false, "print as JSON")
	if _, err := parseInterleaved(fs, args); err != nil {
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
	all, err := st.ListCompanies(ctx)
	if err != nil {
		return err
	}
	if *asJSON {
		return json.NewEncoder(e.stdout).Encode(all)
	}
	w := tabwriter.NewWriter(e.stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tATS\tBOARD\tOPEN JOBS\tLAST CRAWL\tSTATUS")
	for _, c := range all {
		fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%s\t%s\n", truncate(c.Name, 28), c.ATS, truncate(c.BoardSlug, 36),
			c.OpenJobs, day(c.LastCrawledAt), or(c.LastStatus, "never"))
	}
	return w.Flush()
}

func or(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}
