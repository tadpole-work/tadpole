package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"text/tabwriter"
	"time"

	"tadpole.work/tadpole/internal/config"
	"tadpole.work/tadpole/internal/store"
)

const privateDirMode = 0o700

type check struct {
	name   string
	detail string
	ok     bool
}

func runDoctor(ctx context.Context, e *env, args []string) error {
	fs := e.flags("doctor", "")
	if _, err := parseInterleaved(fs, args); err != nil {
		return err
	}
	checks := doctorChecks(ctx, e)
	w := tabwriter.NewWriter(e.stdout, 0, 2, 2, ' ', 0)
	failed := 0
	for _, c := range checks {
		mark := "ok"
		if !c.ok {
			mark = "FAIL"
			failed++
		}
		fmt.Fprintf(w, "%s\t%s\t%s\n", mark, c.name, c.detail)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if failed > 0 {
		return fmt.Errorf("%d check(s) failed", failed)
	}
	return nil
}

func doctorChecks(ctx context.Context, e *env) []check {
	home, err := e.home()
	if err != nil {
		return []check{{"home", err.Error(), false}}
	}
	checks := []check{homeCheck(home)}
	st, err := e.openStore(ctx)
	if err != nil {
		return append(checks, check{"database", err.Error(), false})
	}
	defer st.Close()
	version, err := st.SchemaVersion(ctx)
	checks = append(checks, check{"database", fmt.Sprintf("%s (schema %d)", config.DBPath(home), version), err == nil})
	counts, err := st.Counts(ctx)
	if err != nil {
		return append(checks, check{"counts", err.Error(), false})
	}
	checks = append(checks,
		check{"employers", fmt.Sprintf("%d (%d enabled)", counts.Companies, counts.EnabledCompanies), true},
		check{"jobs", fmt.Sprintf("%d open, %d closed", counts.OpenJobs, counts.ClosedJobs), true},
	)
	checks = append(checks, feedCheck(ctx, e, st, home))
	last, err := st.LastRun(ctx)
	switch {
	case err != nil:
		checks = append(checks, check{"last crawl", err.Error(), false})
	case last == nil:
		checks = append(checks, check{"last crawl", "never; run tadpole crawl", true})
	default:
		state := "unfinished"
		if last.FinishedAt != nil {
			state = "finished"
		}
		checks = append(checks, check{"last crawl", fmt.Sprintf("%s ago, %s: %d employers, %d errors",
			time.Since(last.StartedAt).Round(time.Minute), state, last.Companies, last.Errors), true})
	}
	return checks
}

func homeCheck(home string) check {
	info, err := os.Stat(home)
	if os.IsNotExist(err) {
		return check{"home", home + " (created on first use)", true}
	}
	if err != nil {
		return check{"home", err.Error(), false}
	}
	if perm := info.Mode().Perm(); perm&^privateDirMode != 0 {
		return check{"home", fmt.Sprintf("%s is %o; run chmod 700 %s", home, perm, home), false}
	}
	return check{"home", home, true}
}

func feedCheck(ctx context.Context, e *env, st *store.Store, home string) check {
	client, err := feedClient(e, home)
	if err != nil {
		return check{"feed", err.Error(), false}
	}
	if client.Key == "" {
		return check{"feed", "no license key (optional); the free crawler works without one", true}
	}
	models, _ := st.VectorModels(ctx)
	vectors := 0
	for _, n := range models {
		vectors += n
	}
	detail := fmt.Sprintf("key set, %d job vectors", vectors)
	if last := lastSync(ctx, st); last != "" {
		var summary struct {
			At     time.Time `json:"at"`
			Result struct {
				Upserted     int  `json:"upserted"`
				FromSnapshot bool `json:"fromSnapshot"`
			} `json:"result"`
		}
		if json.Unmarshal([]byte(last), &summary) == nil {
			detail += fmt.Sprintf(", last sync %s ago (%d jobs)", time.Since(summary.At).Round(time.Minute), summary.Result.Upserted)
		}
	} else {
		detail += ", never synced; run tadpole sync"
	}
	return check{"feed", detail, true}
}
