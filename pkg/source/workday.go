package source

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"tadpole.work/tadpole/pkg/fetch"
)

type Workday struct {
	Client     *fetch.Client
	BaseURL    string
	Wait       func(ctx context.Context, host string) error
	WantDetail func(title, location string) bool
}

const (
	workdayPageSize          = 20
	workdayMaxPages          = 100
	workdayUnknownSiteStatus = http.StatusUnprocessableEntity
)

var workdaySenior = regexp.MustCompile(
	`(?i)\b(senior|sr\.?|lead|principal|staff|manager|head of|director|vice president|vp|executive director|managing director)\b`,
)

type workdayPage struct {
	Total    int              `json:"total"`
	Postings []workdayPosting `json:"jobPostings"`
}

type workdayPosting struct {
	Title         string `json:"title"`
	ExternalPath  string `json:"externalPath"`
	LocationsText string `json:"locationsText"`
}

type workdayDetail struct {
	Info struct {
		Title               string   `json:"title"`
		Description         string   `json:"jobDescription"`
		Location            string   `json:"location"`
		AdditionalLocations []string `json:"additionalLocations"`
		StartDate           string   `json:"startDate"`
		EndDate             string   `json:"endDate"`
		ExternalURL         string   `json:"externalUrl"`
		RemoteType          string   `json:"remoteType"`
		Country             struct {
			Descriptor string `json:"descriptor"`
		} `json:"country"`
	} `json:"jobPostingInfo"`
}

type workdayBoard struct {
	tenant, dc, site string
}

func parseWorkdaySlug(slug string) (workdayBoard, error) {
	parts := strings.Split(slug, "/")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return workdayBoard{}, fmt.Errorf("workday slug %q is not tenant/dc/site", slug)
	}
	return workdayBoard{parts[0], parts[1], parts[2]}, nil
}

func (w Workday) Host() string { return "myworkdayjobs.com" }

func (w Workday) BoardHost(slug string) string {
	b, err := parseWorkdaySlug(slug)
	if err != nil {
		return w.Host()
	}
	return b.tenant + "." + b.dc + ".myworkdayjobs.com"
}

func (w Workday) origin(b workdayBoard) string {
	if w.BaseURL != "" {
		return w.BaseURL
	}
	return "https://" + b.tenant + "." + b.dc + ".myworkdayjobs.com"
}

func (w Workday) Fetch(ctx context.Context, slug, _ string) (Result, error) {
	b, err := parseWorkdaySlug(slug)
	if err != nil {
		return Result{Status: StatusError}, err
	}
	origin := w.origin(b)
	api := origin + "/wday/cxs/" + url.PathEscape(b.tenant) + "/" + url.PathEscape(b.site)

	var pages []json.RawMessage
	var postings []workdayPosting
	var firstPageTotal int
	for page := 0; page < workdayMaxPages; page++ {
		body, _ := json.Marshal(map[string]any{
			"appliedFacets": map[string]any{},
			"limit":         workdayPageSize,
			"offset":        page * workdayPageSize,
			"searchText":    "",
		})
		res, err := w.request(ctx, origin, func() (fetch.Response, error) { return w.Client.PostJSON(ctx, api+"/jobs", body) })
		if err != nil {
			return Result{Status: StatusError}, err
		}
		if res.Status == http.StatusNotFound || (page == 0 && res.Status == workdayUnknownSiteStatus) {
			return Result{Status: StatusNotFound, HTTPStatus: res.Status}, nil
		}
		if res.Status != http.StatusOK {
			return Result{Status: StatusError, HTTPStatus: res.Status, RetryAfter: res.RetryAfter}, fmt.Errorf("unexpected HTTP %d", res.Status)
		}
		p, err := decode[workdayPage](res.Body)
		if err != nil {
			return Result{Status: StatusError, HTTPStatus: res.Status}, fmt.Errorf("parse: %w", err)
		}
		pages = append(pages, res.Body)
		postings = append(postings, p.Postings...)
		if page == 0 {
			firstPageTotal = p.Total
		}
		if len(p.Postings) == 0 || len(postings) >= firstPageTotal {
			break
		}
	}

	details := map[string]json.RawMessage{}
	jobs := make([]RawJob, 0, len(postings))
	for _, p := range postings {
		if p.ExternalPath == "" {
			continue
		}
		job := RawJob{
			ExternalID: p.ExternalPath,
			Title:      p.Title,
			Locations:  []string{p.LocationsText},
			ApplyURL:   origin + "/" + b.site + p.ExternalPath,
		}
		if w.wantDetail(p) {
			res, err := w.request(ctx, origin, func() (fetch.Response, error) { return w.Client.Get(ctx, api+p.ExternalPath, "") })
			if err != nil {
				return Result{Status: StatusError}, err
			}
			if res.Status == http.StatusOK {
				d, err := decode[workdayDetail](res.Body)
				if err != nil {
					return Result{Status: StatusError, HTTPStatus: res.Status}, fmt.Errorf("parse %s: %w", p.ExternalPath, err)
				}
				details[p.ExternalPath] = res.Body
				applyDetail(&job, d)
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

func (w Workday) wantDetail(p workdayPosting) bool {
	if w.WantDetail == nil {
		return !workdaySenior.MatchString(p.Title)
	}
	return w.WantDetail(p.Title, p.LocationsText)
}

func (w Workday) request(ctx context.Context, origin string, do func() (fetch.Response, error)) (fetch.Response, error) {
	if w.Wait != nil {
		if err := w.Wait(ctx, hostOf(origin)); err != nil {
			return fetch.Response{}, err
		}
	}
	return do()
}

func applyDetail(job *RawJob, d workdayDetail) {
	i := d.Info
	if i.Title != "" {
		job.Title = i.Title
	}
	job.HTML = i.Description
	if i.Location != "" {
		loc := i.Location
		if c := i.Country.Descriptor; c != "" && !strings.Contains(loc, c) {
			loc += ", " + c
		}
		job.Locations = append([]string{loc}, i.AdditionalLocations...)
	}
	job.WorkplaceHint = strings.ToLower(i.RemoteType)
	if i.ExternalURL != "" {
		job.ApplyURL = i.ExternalURL
	}
	job.PostedAt = parseDate(i.StartDate)
	job.Deadline = parseDate(i.EndDate)
}

func parseDate(s string) *time.Time {
	if s == "" {
		return nil
	}
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return parseTime(s)
	}
	return &t
}
