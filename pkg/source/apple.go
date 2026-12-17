package source

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"

	"tadpole.work/tadpole/pkg/fetch"
)

type Apple struct {
	Client     *fetch.Client
	BaseURL    string
	Wait       func(ctx context.Context, host string) error
	WantDetail func(title, location string) bool
}

const (
	AppleBoard            = "apple"
	appleHost             = "jobs.apple.com"
	appleLocale           = "en-us"
	appleStudentPages     = 15
	appleRecentPages      = 25
	appleStudentTeamParam = "internships-STDNT-INTRN"
)

var appleHydration = []byte(`window.__staticRouterHydrationData = JSON.parse("`)

type appleLocation struct {
	Name        string `json:"name"`
	City        string `json:"city"`
	CountryName string `json:"countryName"`
}

type appleRole struct {
	ID              string          `json:"id"`
	PositionID      string          `json:"positionId"`
	Title           string          `json:"postingTitle"`
	Slug            string          `json:"transformedPostingTitle"`
	Summary         string          `json:"jobSummary"`
	PostedAt        string          `json:"postDateInGMT"`
	HomeOffice      bool            `json:"homeOffice"`
	Locations       []appleLocation `json:"locations"`
	Description     string          `json:"description"`
	MinimumQuals    string          `json:"minimumQualifications"`
	PreferredQuals  string          `json:"preferredQualifications"`
	EducationAndExp string          `json:"educationAndExperience"`
}

type appleData struct {
	LoaderData struct {
		Search *struct {
			Results      []appleRole `json:"searchResults"`
			TotalRecords int         `json:"totalRecords"`
		} `json:"search"`
		JobDetails *struct {
			Job appleRole `json:"jobsData"`
		} `json:"jobDetails"`
	} `json:"loaderData"`
}

func (a Apple) Host() string { return appleHost }

func (a Apple) withWait(wait func(ctx context.Context, host string) error) Source {
	a.Wait = wait
	return a
}

func (a Apple) origin() string {
	if a.BaseURL != "" {
		return a.BaseURL
	}
	return "https://" + appleHost
}

func (a Apple) page(ctx context.Context, u string) (fetch.Response, appleData, error) {
	res, err := getPage(ctx, a.Client, a.Wait, appleHost, u)
	if err != nil || res.Status != http.StatusOK {
		return res, appleData{}, err
	}
	d, err := parseAppleHydration(res.Body)
	return res, d, err
}

func parseAppleHydration(body []byte) (appleData, error) {
	_, rest, ok := bytes.Cut(body, appleHydration)
	if !ok {
		return appleData{}, errors.New("apple page has no hydration data")
	}
	end := -1
	for i := 0; i < len(rest); i++ {
		if rest[i] == '\\' {
			i++
			continue
		}
		if rest[i] == '"' {
			end = i
			break
		}
	}
	if end < 0 {
		return appleData{}, errors.New("apple hydration data is cut off")
	}
	var text string
	if err := json.Unmarshal(append(append([]byte{'"'}, rest[:end]...), '"'), &text); err != nil {
		return appleData{}, fmt.Errorf("apple hydration string: %w", err)
	}
	return decode[appleData]([]byte(text))
}

func (a Apple) Fetch(ctx context.Context, slug, _ string) (Result, error) {
	if slug != AppleBoard {
		return Result{Status: StatusNotFound}, nil
	}
	var pages []json.RawMessage
	var roles []appleRole
	seen := map[string]bool{}
	for _, q := range []struct {
		team  string
		pages int
	}{{appleStudentTeamParam, appleStudentPages}, {"", appleRecentPages}} {
		for page := 1; page <= q.pages; page++ {
			v := url.Values{"sort": {"newest"}, "page": {fmt.Sprint(page)}}
			if q.team != "" {
				v.Set("team", q.team)
			}
			res, d, err := a.page(ctx, a.origin()+"/"+appleLocale+"/search?"+v.Encode())
			if err != nil {
				return Result{Status: StatusError, HTTPStatus: res.Status}, err
			}
			if res.Status != http.StatusOK {
				return unexpected(res)
			}
			if d.LoaderData.Search == nil {
				return Result{Status: StatusError, HTTPStatus: res.Status}, errors.New("apple search page has no results data")
			}
			raw, err := json.Marshal(d.LoaderData.Search)
			if err != nil {
				return Result{Status: StatusError}, err
			}
			pages = append(pages, raw)
			added := 0
			for _, r := range d.LoaderData.Search.Results {
				if r.ID != "" && !seen[r.ID] {
					seen[r.ID] = true
					roles = append(roles, r)
					added++
				}
			}
			if len(d.LoaderData.Search.Results) == 0 || page*len(d.LoaderData.Search.Results) >= d.LoaderData.Search.TotalRecords || added == 0 {
				break
			}
		}
	}
	details := map[string]json.RawMessage{}
	jobs := make([]RawJob, 0, len(roles))
	for _, r := range roles {
		job := r.rawJob()
		if !workdaySenior.MatchString(r.Title) && (a.WantDetail == nil || a.WantDetail(r.Title, strings.Join(job.Locations, "; "))) {
			res, d, err := a.page(ctx, r.detailURL(a.origin()))
			if err != nil {
				return Result{Status: StatusError, HTTPStatus: res.Status}, fmt.Errorf("apple role %s: %w", r.ID, err)
			}
			if res.Status == http.StatusOK && d.LoaderData.JobDetails != nil {
				raw, err := json.Marshal(d.LoaderData.JobDetails.Job)
				if err != nil {
					return Result{Status: StatusError}, err
				}
				details[r.ID] = raw
				job.HTML = d.LoaderData.JobDetails.Job.html()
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

func (r appleRole) detailURL(origin string) string {
	slug := r.Slug
	if slug == "" {
		slug = "role"
	}
	return origin + "/" + appleLocale + "/details/" + url.PathEscape(r.ID) + "/" + url.PathEscape(slug)
}

func (r appleRole) rawJob() RawJob {
	job := RawJob{
		ExternalID: r.ID,
		Title:      r.Title,
		ApplyURL:   r.detailURL("https://" + appleHost),
		PostedAt:   parseLooseTime(r.PostedAt),
		HTML:       textHTML(r.Summary),
	}
	if r.HomeOffice {
		job.WorkplaceHint = "remote"
	}
	for _, l := range r.Locations {
		if place := joinPlace(l.Name, l.CountryName); place != "" {
			job.Locations = append(job.Locations, place)
		}
	}
	return job
}

func (r appleRole) html() string {
	var b strings.Builder
	b.WriteString(textHTML(r.Summary))
	for _, part := range []struct{ title, text string }{
		{"Description", r.Description},
		{"Minimum qualifications", r.MinimumQuals},
		{"Preferred qualifications", r.PreferredQuals},
		{"Education and experience", r.EducationAndExp},
	} {
		if strings.TrimSpace(part.text) != "" {
			fmt.Fprintf(&b, "<h3>%s</h3>%s", part.title, textHTML(part.text))
		}
	}
	return b.String()
}

func textHTML(s string) string {
	var b strings.Builder
	for _, para := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if para = strings.TrimSpace(para); para != "" {
			b.WriteString("<p>" + html.EscapeString(para) + "</p>")
		}
	}
	return b.String()
}

func (a Apple) Count(ctx context.Context, slug string) (int, error) {
	if slug != AppleBoard {
		return 0, nil
	}
	res, d, err := a.page(ctx, a.origin()+"/"+appleLocale+"/search?sort=newest")
	switch {
	case err != nil:
		return 0, err
	case res.Status != http.StatusOK:
		return 0, fmt.Errorf("unexpected HTTP %d", res.Status)
	case d.LoaderData.Search == nil:
		return 0, errors.New("apple search page has no results data")
	}
	return d.LoaderData.Search.TotalRecords, nil
}
