package apply

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"tadpole.work/tadpole/internal/store"
)

type Worker struct {
	Store            *store.Store
	Preparer         Preparer
	Browser          Browser
	Home             string
	DailyCap         int
	ChallengeTimeout time.Duration
	ConfirmTimeout   time.Duration
	Log              *slog.Logger
}

const (
	defaultChallengeTimeout = 5 * time.Minute
	defaultConfirmTimeout   = 60 * time.Second
	finishGrace             = 30 * time.Second
)

func ArtifactsDir(home, applicationID string) string {
	return filepath.Join(home, "applications", applicationID)
}

func (w *Worker) RunOnce(ctx context.Context) (bool, error) {
	app, err := w.Store.ClaimNextApproved(ctx, w.DailyCap)
	if err != nil || app == nil {
		return false, err
	}
	state, detail := w.submit(ctx, *app)
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishGrace)
	defer cancel()
	if state == store.FormChanged {
		return true, nil
	}
	if err := w.Store.FinishSubmission(finishCtx, app.ID, state, detail); err != nil {
		return true, err
	}
	w.Log.Info("application finished", "application", app.ID, "state", state, "detail", detail)
	return true, nil
}

func (w *Worker) submit(ctx context.Context, app store.Application) (store.AppState, string) {
	approved, err := FormOf(app)
	if err != nil {
		return store.Failed, "the saved form is unreadable: " + err.Error()
	}
	job, err := w.Store.GetJob(ctx, app.JobID)
	if err != nil {
		return store.Failed, "could not load the job: " + err.Error()
	}
	current, err := w.Preparer.Prepare(ctx, app.ATS, job.BoardSlug, job.ExternalID)
	switch {
	case errors.Is(err, ErrNeedsHuman):
		return store.NeedsHuman, err.Error()
	case err != nil:
		return store.Failed, "could not reload the form, so nothing was sent: " + err.Error()
	}
	if current.Hash() != app.SchemaHash {
		schema, _ := json.Marshal(current)
		finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishGrace)
		defer cancel()
		if err := w.Store.ReplaceSchema(finishCtx, app.ID, schema, current.Hash(), Diff(approved, current)); err != nil {
			return store.Failed, err.Error()
		}
		return store.FormChanged, ""
	}
	dir := ArtifactsDir(w.Home, app.ID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return store.Failed, err.Error()
	}
	plan := SubmitPlan{ApplicationID: app.ID, Form: current, Fields: FillPlan(current, app.Answers, app.Consents),
		ArtifactsDir: dir, ChallengeTimeout: orDefault(w.ChallengeTimeout, defaultChallengeTimeout),
		ConfirmTimeout: orDefault(w.ConfirmTimeout, defaultConfirmTimeout),
		OnChallenge: func() {
			_ = w.Store.SetSubmittingDetail(context.WithoutCancel(ctx), app.ID, "waiting for you to solve a CAPTCHA in the Chrome window")
		}}
	if payload, err := json.MarshalIndent(map[string]any{"answers": app.Answers, "consents": app.Consents}, "", "  "); err == nil {
		_ = os.WriteFile(filepath.Join(dir, "payload.json"), payload, 0o600)
	}
	res, err := w.Browser.Submit(ctx, plan)
	if err != nil {
		return store.Failed, "the browser could not start, so nothing was sent: " + err.Error()
	}
	switch res.Outcome {
	case OutcomeSubmitted:
		return store.Submitted, res.Detail
	case OutcomeNeedsHuman:
		return store.NeedsHuman, res.Detail
	case OutcomeFailed:
		return store.Failed, res.Detail
	default:
		return store.Unknown, res.Detail
	}
}

func (w *Worker) Loop(ctx context.Context, idle time.Duration) {
	if n, err := w.Store.RecoverInterruptedSubmissions(ctx); err != nil {
		w.Log.Error("recover interrupted submissions", "err", err)
	} else if n > 0 {
		w.Log.Warn("marked interrupted submissions as unknown; confirm them in the dashboard", "count", n)
	}
	for ctx.Err() == nil {
		worked, err := w.RunOnce(ctx)
		wait := idle
		switch {
		case errors.Is(err, store.ErrDailyCap):
			wait = 10 * time.Minute
		case err != nil:
			w.Log.Error("apply worker", "err", err)
		case worked:
			wait = 0
		}
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
	}
}

func FillPlan(form Form, answers map[string]any, consents map[string]string) []FilledField {
	var out []FilledField
	for _, f := range form.Fields {
		var raw any
		if f.Kind == KindConsent {
			v, ok := consents[f.Key]
			if !ok {
				continue
			}
			raw = v
		} else {
			v, ok := answers[f.Key]
			if !ok {
				continue
			}
			raw = v
		}
		values, ok := asStrings(raw)
		if !ok || len(values) == 0 {
			continue
		}
		out = append(out, FilledField{Field: f, Values: values})
	}
	return out
}

func (w *Worker) DryRun(ctx context.Context, applicationID string) (SubmitResult, error) {
	app, err := w.Store.GetApplication(ctx, applicationID)
	if err != nil {
		return SubmitResult{}, err
	}
	form, err := FormOf(app)
	if err != nil {
		return SubmitResult{}, err
	}
	dir := filepath.Join(ArtifactsDir(w.Home, app.ID), "dry-run")
	return w.Browser.Submit(ctx, SubmitPlan{ApplicationID: app.ID, Form: form, Fields: FillPlan(form, app.Answers, app.Consents),
		ArtifactsDir: dir, DryRun: true})
}

func orDefault(d, fallback time.Duration) time.Duration {
	if d <= 0 {
		return fallback
	}
	return d
}
