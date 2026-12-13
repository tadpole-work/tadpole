package apply

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"

	"tadpole.work/tadpole/internal/fetch"
	"tadpole.work/tadpole/internal/profile"
	"tadpole.work/tadpole/internal/store"
)

type Preparer struct {
	Client        *fetch.Client
	Browser       Browser
	GreenhouseAPI string
	FormURL       func(ats, boardSlug, externalID string) string
}

func AshbyFormURL(boardSlug, externalID string) string {
	return "https://jobs.ashbyhq.com/" + url.PathEscape(boardSlug) + "/" + url.PathEscape(externalID) + "/application"
}

func (p Preparer) formURL(ats, boardSlug, externalID string) string {
	if p.FormURL != nil {
		return p.FormURL(ats, boardSlug, externalID)
	}
	switch ats {
	case "greenhouse":
		return GreenhouseFormURL(boardSlug, externalID)
	case "lever":
		return LeverFormURL(boardSlug, externalID)
	case "ashby":
		return AshbyFormURL(boardSlug, externalID)
	}
	return ""
}

func (p Preparer) Prepare(ctx context.Context, ats, boardSlug, externalID string) (Form, error) {
	switch ats {
	case "greenhouse":
		api := p.GreenhouseAPI
		if api == "" {
			api = "https://boards-api.greenhouse.io"
		}
		form, err := prepareGreenhouse(ctx, p.Client, api, boardSlug, externalID)
		if err == nil && p.FormURL != nil {
			form.URL = p.formURL(ats, boardSlug, externalID)
		}
		return form, err
	case "lever":
		return prepareLever(ctx, p.Client, p.formURL(ats, boardSlug, externalID))
	case "ashby":
		if p.Browser == nil {
			return Form{}, ErrNoChrome
		}
		return p.Browser.ExtractForm(ctx, "ashby", p.formURL(ats, boardSlug, externalID))
	default:
		return Form{}, fmt.Errorf("%s forms need an account: %w", ats, ErrNeedsHuman)
	}
}

type Service struct {
	Store    *store.Store
	Home     string
	Preparer Preparer
	NewID    func() string
}

type Prepared struct {
	ApplicationID string         `json:"applicationId"`
	JobID         string         `json:"jobId"`
	ATS           string         `json:"ats"`
	FormURL       string         `json:"formUrl"`
	Prefilled     map[string]any `json:"prefilled"`
	Unanswered    []Field        `json:"unanswered"`
	Consents      []Field        `json:"consentsForTheUser"`
	Warnings      []string       `json:"warnings,omitempty"`
}

var ErrJobClosed = errors.New("this job is closed")

func (s *Service) Prepare(ctx context.Context, jobID string) (Prepared, error) {
	job, err := s.Store.GetJob(ctx, jobID)
	if err != nil {
		return Prepared{}, err
	}
	if job.Status != "open" {
		return Prepared{}, ErrJobClosed
	}
	prof, err := profile.Load(s.Home)
	if err != nil {
		return Prepared{}, err
	}
	form, err := s.Preparer.Prepare(ctx, job.ATS, job.BoardSlug, job.ExternalID)
	if err != nil {
		return Prepared{}, err
	}
	draft := Prefill(form, prof, job.CountryCodes)
	schema, err := json.Marshal(form)
	if err != nil {
		return Prepared{}, err
	}
	id := s.NewID()
	if err := s.Store.CreateApplication(ctx, store.NewApplication{ID: id, JobID: job.ID, ATS: job.ATS, ApplyURL: form.URL,
		FormSchema: schema, SchemaHash: form.Hash(), Answers: draft.Values}); err != nil {
		return Prepared{}, err
	}
	return Prepared{ApplicationID: id, JobID: job.ID, ATS: job.ATS, FormURL: form.URL, Prefilled: draft.Values,
		Unanswered: nonNilFields(draft.Unanswered), Consents: nonNilFields(draft.Consents), Warnings: draft.Warnings}, nil
}

func nonNilFields(f []Field) []Field {
	if f == nil {
		return []Field{}
	}
	return f
}

func FormOf(a store.Application) (Form, error) {
	var f Form
	err := json.Unmarshal(a.FormSchema, &f)
	return f, err
}

func (s *Service) Queue(ctx context.Context, id string, answers map[string]any) (store.Application, error) {
	app, err := s.Store.GetApplication(ctx, id)
	if err != nil {
		return store.Application{}, err
	}
	form, err := FormOf(app)
	if err != nil {
		return store.Application{}, err
	}
	merged := maps.Clone(app.Answers)
	if merged == nil {
		merged = map[string]any{}
	}
	maps.Copy(merged, answers)
	if err := ValidateAnswers(form, merged); err != nil {
		return store.Application{}, err
	}
	if err := s.Store.QueueApplication(ctx, id, merged); err != nil {
		return store.Application{}, err
	}
	return s.Store.GetApplication(ctx, id)
}

func (s *Service) Approve(ctx context.Context, id string, consents map[string]string) error {
	app, err := s.Store.GetApplication(ctx, id)
	if err != nil {
		return err
	}
	form, err := FormOf(app)
	if err != nil {
		return err
	}
	if err := ValidateConsents(form, consents); err != nil {
		return err
	}
	return s.Store.ApproveApplication(ctx, id, consents)
}
