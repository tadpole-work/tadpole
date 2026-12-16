package ui

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"tadpole.work/tadpole/internal/apply"
	"tadpole.work/tadpole/pkg/store"
)

var artifactFiles = []string{"before.png", "after.png", "failed.png"}

type appRow struct {
	Key, Label, Kind, Value string
	Required, Consent       bool
	Options                 []string
}

type appView struct {
	store.Application
	Consents    []appRow
	Drafted     []appRow
	Autofilled  []appRow
	Reviewable  bool
	Uncertain   bool
	Screenshots []string
}

type applicationsData struct {
	layout
	Review  []appView
	Check   []appView
	History []appView
	Any     bool
	Error   string
}

func (s *Server) viewApplication(a store.Application) appView {
	v := appView{Application: a, Reviewable: a.State == store.AwaitingApproval, Uncertain: a.State == store.Unknown}
	if form, err := apply.FormOf(a); err == nil {
		for _, f := range form.Fields {
			row := appRow{Key: f.Key, Label: f.Label, Kind: string(f.Kind), Required: f.Required, Consent: f.Kind == apply.KindConsent, Options: f.Options}
			if value, ok := a.Answers[f.Key]; ok {
				row.Value = fmt.Sprint(value)
			} else if !row.Consent {
				row.Value = "(left blank)"
			}
			switch f.Kind {
			case apply.KindConsent:
				v.Consents = append(v.Consents, row)
			case apply.KindCustom:
				v.Drafted = append(v.Drafted, row)
			default:
				v.Autofilled = append(v.Autofilled, row)
			}
		}
	}
	for _, name := range artifactFiles {
		if _, err := os.Stat(filepath.Join(apply.ArtifactsDir(s.Home, a.ID), name)); err == nil {
			v.Screenshots = append(v.Screenshots, name)
		}
	}
	return v
}

func (s *Server) applicationsPage(w http.ResponseWriter, r *http.Request) {
	d := applicationsData{layout: s.layout(r.Context(), "Applications", "applications")}
	buckets := []struct {
		into   *[]appView
		states []store.AppState
	}{
		{&d.Review, []store.AppState{store.AwaitingApproval}},
		{&d.Check, []store.AppState{store.Unknown, store.NeedsHuman, store.FormChanged}},
		{&d.History, []store.AppState{store.Approved, store.Submitting, store.Submitted, store.Failed, store.Discarded, store.Draft}},
	}
	for _, b := range buckets {
		apps, err := s.Store.ListApplications(r.Context(), b.states, 100)
		if err != nil {
			d.Error = err.Error()
			break
		}
		for _, a := range apps {
			*b.into = append(*b.into, s.viewApplication(a))
		}
		d.Any = d.Any || len(apps) > 0
	}
	s.render(w, "applications", "layout", d)
}

func (s *Server) renderApplication(w http.ResponseWriter, r *http.Request, id string, actionErr error) {
	a, err := s.Store.GetApplication(r.Context(), id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	v := s.viewApplication(a)
	if actionErr != nil {
		v.Detail = "Not done: " + actionErr.Error()
	}
	s.render(w, "applications", "application", v)
}

func (s *Server) approveApplication(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	consents := map[string]string{}
	for key, values := range r.PostForm {
		if field, ok := strings.CutPrefix(key, "consent:"); ok && len(values) == 1 && values[0] != "" {
			consents[field] = values[0]
		}
	}
	s.renderApplication(w, r, id, s.Apply.Approve(r.Context(), id, consents))
}

func (s *Server) discardApplication(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.renderApplication(w, r, id, s.Store.DiscardApplication(r.Context(), id))
}

func (s *Server) resolveApplication(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.renderApplication(w, r, id, s.Store.ResolveUnknown(r.Context(), id, r.URL.Query().Get("submitted") == "yes"))
}

func (s *Server) applicationArtifact(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	if !slices.Contains(artifactFiles, name) {
		http.NotFound(w, r)
		return
	}
	id := r.PathValue("id")
	if _, err := s.Store.GetApplication(r.Context(), id); errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, filepath.Join(apply.ArtifactsDir(s.Home, id), name))
}
