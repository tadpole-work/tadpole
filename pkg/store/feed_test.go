package store

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"sync"
	"testing"

	"tadpole.work/tadpole/pkg/normalize"
)

func openAt(t *testing.T, name string) *Store {
	t.Helper()
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func openJobs(t *testing.T, s *Store) map[string]string {
	t.Helper()
	rows, err := s.read.Query(`SELECT id, row_hash FROM jobs WHERE status = 'open' AND duplicate_of IS NULL`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, hash string
		if err := rows.Scan(&id, &hash); err != nil {
			t.Fatal(err)
		}
		out[id] = hash
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func syncAll(t *testing.T, server, client *Store, cursor int64, pageSize int) {
	t.Helper()
	ctx := context.Background()
	for {
		page, err := server.Changes(ctx, cursor, pageSize)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := client.ApplyFeed(ctx, page.Records, page.To); err != nil {
			t.Fatal(err)
		}
		cursor = page.To
		if !page.More {
			return
		}
	}
}

func TestSyncDuringConcurrentWritesConverges(t *testing.T) {
	ctx := context.Background()
	server := openAt(t, "server.db")
	server.RecordChanges(true)
	companies := seedCompanies(t, server, 3)
	deltaClient := openAt(t, "delta.db")
	snapshotClient := openAt(t, "snapshot.db")

	var writer sync.WaitGroup
	stop := make(chan struct{})
	writer.Go(func() {
		rng := rand.New(rand.NewPCG(7, 7))
		for round := 0; ; round++ {
			select {
			case <-stop:
				return
			default:
			}
			run := fmt.Sprintf("run%d", round)
			if err := server.CreateRun(ctx, run, "schedule"); err != nil {
				t.Error(err)
				return
			}
			company := companies[rng.IntN(len(companies))]
			var jobs []normalize.Job
			var listed []string
			for k := range 30 {
				if rng.IntN(4) == 0 {
					continue
				}
				ext := fmt.Sprint(k)
				j := job(ext, fmt.Sprintf("Engineer %d", k), "gb:london", "GB", fmt.Sprintf("v%d", rng.IntN(3)))
				j.DedupKey = company + ext
				jobs = append(jobs, j)
				listed = append(listed, ext)
			}
			if _, err := server.RecordCrawl(ctx, CrawlOutcome{RunID: run, CompanyID: company, Status: "ok", ListedExternalIDs: listed, Jobs: jobs}); err != nil {
				t.Error(err)
				return
			}
		}
	})

	var cursor int64
	for range 40 {
		page, err := server.Changes(ctx, cursor, 7)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := deltaClient.ApplyFeed(ctx, page.Records, page.To); err != nil {
			t.Fatal(err)
		}
		cursor = page.To
	}

	var snapshotTo int64
	var snapshotJobs []FeedRecord
	if err := server.Snapshot(ctx, func(to int64) error { snapshotTo = to; return nil }, func(j FeedJob) error {
		snapshotJobs = append(snapshotJobs, FeedRecord{Op: "upsert", JobID: j.ID, ObservedAt: j.ObservedAt, Job: &j})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := snapshotClient.ApplyFeed(ctx, snapshotJobs, snapshotTo); err != nil {
		t.Fatal(err)
	}

	close(stop)
	writer.Wait()
	syncAll(t, server, deltaClient, cursor, 7)
	syncAll(t, server, snapshotClient, snapshotTo, 50)

	want := openJobs(t, server)
	if len(want) == 0 {
		t.Fatal("the writer produced no open jobs")
	}
	for name, client := range map[string]*Store{"delta": deltaClient, "snapshot": snapshotClient} {
		got := openJobs(t, client)
		if len(got) != len(want) {
			t.Errorf("%s client has %d open jobs, server has %d", name, len(got), len(want))
		}
		for id, hash := range want {
			if got[id] != hash {
				t.Errorf("%s client: job %s hash %q, server %q", name, id, got[id], hash)
				break
			}
		}
	}
	if c, _ := deltaClient.Setting(ctx, FeedCursorSetting); c == "" {
		t.Fatal("the cursor was not saved with the data")
	}
}

func TestExpiredCursorIsRefused(t *testing.T) {
	ctx := context.Background()
	server := openAt(t, "server.db")
	server.RecordChanges(true)
	ids := seedCompanies(t, server, 1)
	for round := range 3 {
		run := fmt.Sprint(round)
		_ = server.CreateRun(ctx, run, "manual")
		j := job("1", "Engineer", "gb:london", "GB", fmt.Sprint(round))
		if _, err := server.RecordCrawl(ctx, CrawlOutcome{RunID: run, CompanyID: ids[0], Status: "ok", ListedExternalIDs: []string{"1"}, Jobs: []normalize.Job{j}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := server.write.Exec(`DELETE FROM job_changes WHERE seq < 3`); err != nil {
		t.Fatal(err)
	}
	if _, err := server.Changes(ctx, 1, 10); !errors.Is(err, ErrCursorExpired) {
		t.Fatalf("want ErrCursorExpired, got %v", err)
	}
	if _, err := server.Changes(ctx, 2, 10); err != nil {
		t.Fatalf("a cursor right before the oldest change is still valid: %v", err)
	}
}
