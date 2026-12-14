package source

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"

	"tadpole.work/tadpole/pkg/fetch"
)

type SmartRecruiters struct {
	Client     *fetch.Client
	BaseURL    string
	WantDetail func(title, location string) bool
}

const (
	smartRecruitersPageSize = 100
	smartRecruitersMaxPages = 100
)

type smartRecruitersPosting struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	ReleasedDate string `json:"releasedDate"`
	Location     struct {
		City         string `json:"city"`
		Region       string `json:"region"`
		Country      string `json:"country"`
		FullLocation string `json:"fullLocation"`
		Remote       bool   `json:"remote"`
		Hybrid       bool   `json:"hybrid"`
	} `json:"location"`
	ExperienceLevel struct {
		ID string `json:"id"`
	} `json:"experienceLevel"`
}

type smartRecruitersPage struct {
	TotalFound int                      `json:"totalFound"`
	Content    []smartRecruitersPosting `json:"content"`
}

type smartRecruitersSection struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

type smartRecruitersDetail struct {
	PostingURL string `json:"postingUrl"`
	JobAd      struct {
		Sections struct {
			Company        smartRecruitersSection `json:"companyDescription"`
			Job            smartRecruitersSection `json:"jobDescription"`
			Qualifications smartRecruitersSection `json:"qualifications"`
			Additional     smartRecruitersSection `json:"additionalInformation"`
		} `json:"sections"`
	} `json:"jobAd"`
}

var smartRecruitersSenior = map[string]bool{"director": true, "executive": true}

func (s SmartRecruiters) Host() string { return hostOf(s.BaseURL) }

func (s SmartRecruiters) Fetch(ctx context.Context, slug, _ string) (Result, error) {
	api := s.BaseURL + "/v1/companies/" + url.PathEscape(slug) + "/postings"
	var pages []json.RawMessage
	var postings []smartRecruitersPosting
	for page := 0; page < smartRecruitersMaxPages; page++ {
		res, err := s.Client.Get(ctx, fmt.Sprintf("%s?limit=%d&offset=%d", api, smartRecruitersPageSize, page*smartRecruitersPageSize), "")
		if err != nil {
			return Result{Status: StatusError}, err
		}
		if res.Status == http.StatusNotFound {
			return Result{Status: StatusNotFound, HTTPStatus: res.Status}, nil
		}
		if res.Status != http.StatusOK {
			return Result{Status: StatusError, HTTPStatus: res.Status, RetryAfter: res.RetryAfter}, fmt.Errorf("unexpected HTTP %d", res.Status)
		}
		p, err := decode[smartRecruitersPage](res.Body)
		if err != nil {
			return Result{Status: StatusError, HTTPStatus: res.Status}, fmt.Errorf("parse: %w", err)
		}
		pages = append(pages, res.Body)
		postings = append(postings, p.Content...)
		if len(p.Content) == 0 || len(postings) >= p.TotalFound {
			break
		}
	}
	details := map[string]json.RawMessage{}
	jobs := make([]RawJob, 0, len(postings))
	for _, p := range postings {
		hint := ""
		switch {
		case p.Location.Remote:
			hint = "remote"
		case p.Location.Hybrid:
			hint = "hybrid"
		}
		job := RawJob{
			ExternalID:    p.ID,
			Title:         p.Name,
			Locations:     []string{joinPlace(p.Location.City, p.Location.Region, strings.ToUpper(p.Location.Country))},
			WorkplaceHint: hint,
			ApplyURL:      "https://jobs.smartrecruiters.com/" + url.PathEscape(slug) + "/" + url.PathEscape(p.ID),
			PostedAt:      parseTime(p.ReleasedDate),
		}
		if !smartRecruitersSenior[p.ExperienceLevel.ID] && !workdaySenior.MatchString(p.Name) && (s.WantDetail == nil || s.WantDetail(p.Name, p.Location.FullLocation)) {
			res, err := s.Client.Get(ctx, api+"/"+url.PathEscape(p.ID), "")
			if err != nil {
				return Result{Status: StatusError}, err
			}
			if res.Status == http.StatusOK {
				d, err := decode[smartRecruitersDetail](res.Body)
				if err != nil {
					return Result{Status: StatusError, HTTPStatus: res.Status}, fmt.Errorf("parse %s: %w", p.ID, err)
				}
				details[p.ID] = res.Body
				sec := d.JobAd.Sections
				var body strings.Builder
				for _, part := range []smartRecruitersSection{sec.Job, sec.Qualifications, sec.Additional, sec.Company} {
					if part.Text != "" {
						fmt.Fprintf(&body, "<h3>%s</h3>%s", html.EscapeString(part.Title), part.Text)
					}
				}
				job.HTML = body.String()
				if d.PostingURL != "" {
					job.ApplyURL = d.PostingURL
				}
			}
		}
		jobs = append(jobs, job)
	}
	raw, err := json.Marshal(map[string]any{"pages": pages, "details": details})
	if err != nil {
		return Result{Status: StatusError}, err
	}
	return Result{Status: StatusOK, HTTPStatus: http.StatusOK, Raw: raw, Jobs: jobs}, nil
}
