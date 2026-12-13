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
	"tadpole.work/tadpole/internal/store"
)

var artifactFiles = []string{"before.png", "after.png", "failed.png"}

const (
	waitingGroup = "Waiting for your approval"
	unknownGroup = "Did these reach the employer?"
)

type appRow struct {
	Key, Label, Kind, Value string
	Required, Consent       bool
	Options                 []string
}

type appView struct {
	store.Application
	Rows        []appRow
	Reviewable  bool
	Uncertain   bool
	Screenshots []string
}

type appGroup struct {
	Title string
	Apps  []appView
}

type summaryTile struct {
	Label string
	Count int
	Note  string
}

type applicationsData struct {
	layout
	Groups []appGroup
	Tiles  []summaryTile
	Any    bool
	Error  string
}

func summarise(groups []appGroup) []summaryTile {
	count := func(title string) int {
		for _, g := range groups {
			if g.Title == title {
				return len(g.Apps)
			}
		}
		return 0
	}
	var sent, interviewing, offers int
	for _, g := range groups {
		for _, a := range g.Apps {
			switch {
			case a.Outcome == "offer":
				offers++
			case a.Outcome == "interviewing":
				interviewing++
			}
			if a.State == store.Submitted {
				sent++
			}
		}
	}
	return []summaryTile{
		{"Waiting for you", count(waitingGroup), "Nothing is sent until you approve"},
		{"Needs a check", count(unknownGroup), "Confirm whether these were sent"},
		{"Sent", sent, "Submitted in a visible browser"},
		{"Interviewing", interviewing, "Marked by you or your agent"},
		{"Offers", offers, "Marked by you or your agent"},
	}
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
			v.Rows = append(v.Rows, row)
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
	groups := []struct {
		title  string
		states []store.AppState
	}{
		{waitingGroup, []store.AppState{store.AwaitingApproval}},
		{unknownGroup, []store.AppState{store.Unknown}},
		{"Needs you", []store.AppState{store.NeedsHuman, store.FormChanged, store.Draft}},
		{"Sending", []store.AppState{store.Approved, store.Submitting}},
		{"History", []store.AppState{store.Submitted, store.Failed, store.Discarded}},
	}
	for _, g := range groups {
		apps, err := s.Store.ListApplications(r.Context(), g.states, 100)
		if err != nil {
			d.Error = err.Error()
			break
		}
		group := appGroup{Title: g.title}
		for _, a := range apps {
			group.Apps = append(group.Apps, s.viewApplication(a))
		}
		d.Any = d.Any || len(apps) > 0
		d.Groups = append(d.Groups, group)
	}
	d.Tiles = summarise(d.Groups)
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
