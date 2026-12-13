package store

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"tadpole.work/tadpole/internal/normalize"
)

func seedJobs(t *testing.T, s *Store, titles ...string) []string {
	t.Helper()
	ctx := context.Background()
	company := seedCompanies(t, s, 1)[0]
	if err := s.CreateRun(ctx, "seed", "manual"); err != nil {
		t.Fatal(err)
	}
	var jobs []normalize.Job
	var listed, ids []string
	for i, title := range titles {
		ext := fmt.Sprint(i)
		jobs = append(jobs, job(ext, title, "gb:london", "GB", "desc"))
		listed = append(listed, ext)
		ids = append(ids, JobID(company, ext))
	}
	if _, err := s.RecordCrawl(ctx, CrawlOutcome{RunID: "seed", CompanyID: company, Status: "ok", ListedExternalIDs: listed, Jobs: jobs}); err != nil {
		t.Fatal(err)
	}
	return ids
}

func newApp(t *testing.T, s *Store, id, jobID string) error {
	t.Helper()
	return s.CreateApplication(context.Background(), NewApplication{ID: id, JobID: jobID, ATS: "greenhouse",
		ApplyURL: "https://job-boards.greenhouse.io/x", FormSchema: []byte(`{"fields":[]}`), SchemaHash: "h1"})
}

func approve(t *testing.T, s *Store, id string) {
	t.Helper()
	ctx := context.Background()
	if err := s.QueueApplication(ctx, id, map[string]any{"q1": "yes"}); err != nil {
		t.Fatal(err)
	}
	if err := s.ApproveApplication(ctx, id, map[string]string{}); err != nil {
		t.Fatal(err)
	}
}

func TestApplicationLifecycle(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	jobs := seedJobs(t, s, "Backend Engineer")
	if err := newApp(t, s, "a1", jobs[0]); err != nil {
		t.Fatal(err)
	}
	if err := s.ApproveApplication(ctx, "a1", nil); !errors.Is(err, ErrWrongState) {
		t.Fatalf("a draft must be queued before approval, got %v", err)
	}
	approve(t, s, "a1")
	got, err := s.ClaimNextApproved(ctx, 10)
	if err != nil || got == nil || got.ID != "a1" || got.State != Submitting || got.Answers["q1"] != "yes" {
		t.Fatalf("claim: %+v %v", got, err)
	}
	if again, err := s.ClaimNextApproved(ctx, 10); err != nil || again != nil {
		t.Fatalf("a submitting application was claimed twice: %+v %v", again, err)
	}
	if err := s.FinishSubmission(ctx, "a1", Submitted, "confirmation page"); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkOutcome(ctx, "a1", "interviewing"); err != nil {
		t.Fatal(err)
	}
	final, _ := s.GetApplication(ctx, "a1")
	if final.State != Submitted || final.SubmittedAt == nil || final.Outcome != "interviewing" || final.Title != "Backend Engineer" {
		t.Fatalf("final: %+v", final)
	}
}

func TestDuplicateGuard(t *testing.T) {
	s, _ := openTemp(t)
	jobs := seedJobs(t, s, "Backend Engineer", "backend   engineer", "Frontend Engineer")
	if err := newApp(t, s, "a1", jobs[0]); err != nil {
		t.Fatal(err)
	}
	if err := newApp(t, s, "a2", jobs[0]); !errors.Is(err, ErrDuplicateApplication) {
		t.Fatalf("same job twice: %v", err)
	}
	if err := newApp(t, s, "a3", jobs[1]); !errors.Is(err, ErrDuplicateApplication) {
		t.Fatalf("same title at the same company: %v", err)
	}
	if err := newApp(t, s, "a4", jobs[2]); err != nil {
		t.Fatalf("a different role is allowed: %v", err)
	}
	if err := s.DiscardApplication(context.Background(), "a1"); err != nil {
		t.Fatal(err)
	}
	if err := newApp(t, s, "a5", jobs[0]); err != nil {
		t.Fatalf("a discarded draft no longer blocks the job: %v", err)
	}
}

func TestDailyCapCountsAttemptsIncludingUnknown(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	jobs := seedJobs(t, s, "A", "B", "C")
	for i, j := range jobs {
		id := fmt.Sprintf("a%d", i)
		if err := newApp(t, s, id, j); err != nil {
			t.Fatal(err)
		}
		approve(t, s, id)
	}
	first, _ := s.ClaimNextApproved(ctx, 2)
	if err := s.FinishSubmission(ctx, first.ID, Submitted, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimNextApproved(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if n, err := s.RecoverInterruptedSubmissions(ctx); err != nil || n != 1 {
		t.Fatalf("recovered %d, %v", n, err)
	}
	if _, err := s.ClaimNextApproved(ctx, 2); !errors.Is(err, ErrDailyCap) {
		t.Fatalf("want ErrDailyCap after a submitted and an unknown attempt, got %v", err)
	}
	unknown, _ := s.ListApplications(ctx, []AppState{Unknown}, 10)
	if len(unknown) != 1 {
		t.Fatalf("unknown applications: %+v", unknown)
	}
	if _, err := s.ClaimNextApproved(ctx, 1000); err != nil {
		t.Fatalf("the cap is clamped to %d, so a third attempt is allowed: %v", HardDailyCap, err)
	}
	if err := s.ResolveUnknown(ctx, unknown[0].ID, true); err != nil {
		t.Fatal(err)
	}
}

func TestOnlyOneProcessClaimsAnApplication(t *testing.T) {
	ctx := context.Background()
	first, path := openTemp(t)
	jobs := seedJobs(t, first, "A")
	if err := newApp(t, first, "a1", jobs[0]); err != nil {
		t.Fatal(err)
	}
	approve(t, first, "a1")
	second, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	var wins int
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, s := range []*Store{first, second, first, second} {
		wg.Go(func() {
			got, err := s.ClaimNextApproved(ctx, 10)
			if err != nil {
				t.Error(err)
			}
			if got != nil {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if wins != 1 {
		t.Fatalf("%d processes claimed the same application", wins)
	}
}
