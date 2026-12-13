package apply

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"tadpole.work/tadpole/internal/fetch"
	"tadpole.work/tadpole/internal/normalize"
	"tadpole.work/tadpole/internal/profile"
	"tadpole.work/tadpole/internal/store"
)

type fakeBrowser struct {
	result  SubmitResult
	block   bool
	plans   []SubmitPlan
	started chan struct{}
}

func (f *fakeBrowser) ExtractForm(context.Context, string, string) (Form, error) {
	return Form{}, ErrNeedsHuman
}

func (f *fakeBrowser) Submit(ctx context.Context, plan SubmitPlan) (SubmitResult, error) {
	f.plans = append(f.plans, plan)
	if f.block {
		close(f.started)
		<-ctx.Done()
		return SubmitResult{Outcome: OutcomeUnknown, Detail: "stopped"}, nil
	}
	return f.result, nil
}

type world struct {
	store   *store.Store
	service *Service
	worker  *Worker
	browser *fakeBrowser
	jobID   string
	mutate  *atomic.Bool
}

func newWorld(t *testing.T) *world {
	t.Helper()
	ctx := context.Background()
	home := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(home, "tadpole.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.AddCompanies(ctx, []store.Seed{{Name: "Anthropic", ATS: "greenhouse", BoardSlug: "anthropic"}}); err != nil {
		t.Fatal(err)
	}
	company := store.CompanyID("greenhouse", "anthropic")
	if err := st.CreateRun(ctx, "seed", "manual"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.RecordCrawl(ctx, store.CrawlOutcome{RunID: "seed", CompanyID: company, Status: "ok",
		ListedExternalIDs: []string{"5456619008"}, Jobs: []normalize.Job{{ExternalID: "5456619008", Title: "Research Engineer",
			ApplyURL: "https://job-boards.greenhouse.io/anthropic/jobs/5456619008", CountryCodes: []string{"US"},
			WorkMode: "onsite", RuleType: "not_early_careers", RuleTypeConfidence: 0.9, Seniority: "unspecified",
			DedupKey: "k", ContentHash: "c"}}}); err != nil {
		t.Fatal(err)
	}
	if err := profile.Save(home, sampleProfile(t)); err != nil {
		t.Fatal(err)
	}
	questions := fixture(t, "greenhouse_questions.json")
	mutate := &atomic.Bool{}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := questions
		if mutate.Load() {
			body = []byte(strings.Replace(string(questions), `"Why Anthropic?"`, `"Why Anthropic?"},{"required":true,"label":"New question","fields":[{"name":"question_new","type":"input_text","values":[]}]},{"required":false,"label":"x"`, 1))
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(api.Close)
	browser := &fakeBrowser{result: SubmitResult{Outcome: OutcomeSubmitted, Detail: "confirmed"}, started: make(chan struct{})}
	preparer := Preparer{Client: fetch.New(), GreenhouseAPI: api.URL, Browser: browser}
	var n atomic.Int32
	return &world{
		store: st, browser: browser, mutate: mutate, jobID: store.JobID(company, "5456619008"),
		service: &Service{Store: st, Home: home, Preparer: preparer, NewID: func() string { return "a_" + string(rune('0'+n.Add(1))) }},
		worker:  &Worker{Store: st, Preparer: preparer, Browser: browser, Home: home, DailyCap: 10, Log: slog.New(slog.NewTextHandler(io.Discard, nil))},
	}
}

func (w *world) prepareAndApprove(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	prepared, err := w.service.Prepare(ctx, w.jobID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.service.Queue(ctx, prepared.ApplicationID, map[string]any{}); !errors.Is(err, ErrAnswersIncomplete) {
		t.Fatalf("queueing without the custom answers should fail, got %v", err)
	}
	answers := map[string]any{}
	for _, f := range prepared.Unanswered {
		switch {
		case len(f.Options) > 0:
			answers[f.Key] = f.Options[0]
		case f.Required:
			answers[f.Key] = "An answer"
		}
	}
	if _, err := w.service.Queue(ctx, prepared.ApplicationID, answers); err != nil {
		t.Fatal(err)
	}
	if err := w.service.Approve(ctx, prepared.ApplicationID, nil); err == nil {
		t.Fatal("approving without the arbitration consents should fail")
	}
	consents := map[string]string{}
	for _, f := range prepared.Consents {
		consents[f.Key] = f.Options[0]
	}
	if err := w.service.Approve(ctx, prepared.ApplicationID, consents); err != nil {
		t.Fatal(err)
	}
	return prepared.ApplicationID
}

func TestWorkerSubmitsAnApprovedApplication(t *testing.T) {
	w := newWorld(t)
	id := w.prepareAndApprove(t)
	worked, err := w.worker.RunOnce(context.Background())
	if err != nil || !worked {
		t.Fatalf("RunOnce: %v %v", worked, err)
	}
	app, _ := w.store.GetApplication(context.Background(), id)
	if app.State != store.Submitted {
		t.Fatalf("state %s: %s", app.State, app.Detail)
	}
	plan := w.browser.plans[0]
	filled := map[string][]string{}
	for _, f := range plan.Fields {
		filled[f.Field.Key] = f.Values
	}
	if filled["first_name"][0] != "Sam" || len(filled["question_19018752008"]) != 1 || filled["resume"] == nil {
		t.Fatalf("plan: %v", filled)
	}
	if _, err := os.Stat(filepath.Join(plan.ArtifactsDir, "payload.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := w.service.Prepare(context.Background(), w.jobID); !errors.Is(err, store.ErrDuplicateApplication) {
		t.Fatalf("a second application to the same job must be refused, got %v", err)
	}
}

func TestWorkerStopsWhenTheFormChangedAfterApproval(t *testing.T) {
	w := newWorld(t)
	id := w.prepareAndApprove(t)
	w.mutate.Store(true)
	if _, err := w.worker.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	app, _ := w.store.GetApplication(context.Background(), id)
	if app.State != store.FormChanged || !strings.Contains(app.Detail, "New question") || len(w.browser.plans) != 0 {
		t.Fatalf("state %s detail %q plans %d", app.State, app.Detail, len(w.browser.plans))
	}
	var form Form
	_ = json.Unmarshal(app.FormSchema, &form)
	if _, ok := form.Field("question_new"); !ok {
		t.Fatal("the new form was not saved for the user to answer")
	}
}

func TestShutdownDuringSubmitLeavesTheApplicationUnknown(t *testing.T) {
	w := newWorld(t)
	id := w.prepareAndApprove(t)
	w.browser.block = true
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := w.worker.RunOnce(ctx)
		done <- err
	}()
	<-w.browser.started
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	app, _ := w.store.GetApplication(context.Background(), id)
	if app.State != store.Unknown {
		t.Fatalf("state %s", app.State)
	}
	if claimed, _ := w.store.ClaimNextApproved(context.Background(), 10); claimed != nil {
		t.Fatal("an unknown application must never be retried automatically")
	}
}
