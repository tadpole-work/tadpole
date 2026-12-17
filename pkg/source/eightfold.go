package source

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"tadpole.work/tadpole/pkg/fetch"
)

type Eightfold struct {
	Client     *fetch.Client
	BaseURL    string
	Wait       func(ctx context.Context, host string) error
	WantDetail func(title, location string) bool
}

const (
	eightfoldPageSize = 10
	eightfoldMaxPages = 500
)

type eightfoldBoard struct{ host, domain string }

func parseEightfoldSlug(slug string) (eightfoldBoard, error) {
	host, domain, ok := strings.Cut(slug, "/")
	if !ok || !validHostname(host) || !validHostname(domain) {
		return eightfoldBoard{}, fmt.Errorf("eightfold slug %q is not host/domain", slug)
	}
	return eightfoldBoard{strings.ToLower(host), strings.ToLower(domain)}, nil
}

type eightfoldPosition struct {
	ID           json.Number `json:"id"`
	Name         string      `json:"name"`
	Location     string      `json:"location"`
	Locations    []string    `json:"locations"`
	Created      int64       `json:"t_create"`
	Workplace    string      `json:"work_location_option"`
	CanonicalURL string      `json:"canonicalPositionUrl"`
	Description  string      `json:"job_description"`
}

type eightfoldList struct {
	Positions []eightfoldPosition `json:"positions"`
	Count     int                 `json:"count"`
}

var eightfoldWorkplace = map[string]string{"remote": "remote", "hybrid": "hybrid", "onsite": "onsite"}

func (s Eightfold) Host() string { return "eightfold.ai" }

func (s Eightfold) BoardHost(slug string) string {
	if b, err := parseEightfoldSlug(slug); err == nil {
		return b.host
	}
	return s.Host()
}

func (s Eightfold) withWait(wait func(ctx context.Context, host string) error) Source {
	s.Wait = wait
	return s
}

func (s Eightfold) origin(b eightfoldBoard) string {
	if s.BaseURL != "" {
		return s.BaseURL
	}
	return "https://" + b.host
}

func (s Eightfold) get(ctx context.Context, host, u string) (fetch.Response, error) {
	if err := waitFor(ctx, s.Wait, host); err != nil {
		return fetch.Response{}, err
	}
	return s.Client.Get(ctx, u, "")
}

func (s Eightfold) Fetch(ctx context.Context, slug, _ string) (Result, error) {
	b, err := parseEightfoldSlug(slug)
	if err != nil {
		return Result{Status: StatusError}, err
	}
	api := s.origin(b) + "/api/apply/v2/jobs"
	domain := url.QueryEscape(b.domain)
	var pages []json.RawMessage
	var positions []eightfoldPosition
	seen := map[string]bool{}
	for page := 0; page < eightfoldMaxPages; page++ {
		res, err := s.get(ctx, b.host, fmt.Sprintf("%s?domain=%s&start=%d&num=%d", api, domain, len(positions), eightfoldPageSize))
		if err != nil {
			return Result{Status: StatusError, HTTPStatus: res.Status}, err
		}
		if res.Status == http.StatusNotFound {
			if page == 0 {
				return notFound(res), nil
			}
			break
		}
		if res.Status != http.StatusOK {
			return unexpected(res)
		}
		l, err := decode[eightfoldList](res.Body)
		if err != nil {
			return Result{Status: StatusError, HTTPStatus: res.Status}, fmt.Errorf("parse: %w", err)
		}
		pages = append(pages, res.Body)
		added := 0
		for _, p := range l.Positions {
			if id := p.ID.String(); id != "" && !seen[id] {
				seen[id] = true
				positions = append(positions, p)
				added++
			}
		}
		if added == 0 || len(positions) >= l.Count {
			break
		}
	}
	details := map[string]json.RawMessage{}
	jobs := make([]RawJob, 0, len(positions))
	for _, p := range positions {
		id := p.ID.String()
		locs := p.Locations
		if len(locs) == 0 && p.Location != "" {
			locs = []string{p.Location}
		}
		job := RawJob{
			ExternalID:    id,
			Title:         strings.TrimSpace(p.Name),
			Locations:     locs,
			WorkplaceHint: eightfoldWorkplace[strings.ToLower(p.Workplace)],
			ApplyURL:      p.CanonicalURL,
			HTML:          p.Description,
		}
		if job.ApplyURL == "" {
			job.ApplyURL = "https://" + b.host + "/careers/job/" + url.PathEscape(id) + "?domain=" + domain
		}
		if p.Created > 0 {
			t := time.Unix(p.Created, 0).UTC()
			job.PostedAt = &t
		}
		if !workdaySenior.MatchString(job.Title) && (s.WantDetail == nil || s.WantDetail(job.Title, strings.Join(locs, "; "))) {
			res, err := s.get(ctx, b.host, api+"/"+url.PathEscape(id)+"?domain="+domain)
			if err != nil {
				return Result{Status: StatusError}, err
			}
			if res.Status == http.StatusOK {
				d, err := decode[eightfoldPosition](res.Body)
				if err != nil {
					return Result{Status: StatusError, HTTPStatus: res.Status}, fmt.Errorf("parse %s: %w", id, err)
				}
				details[id] = res.Body
				if strings.TrimSpace(d.Description) != "" {
					job.HTML = d.Description
				}
				if w := eightfoldWorkplace[strings.ToLower(d.Workplace)]; w != "" {
					job.WorkplaceHint = w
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
