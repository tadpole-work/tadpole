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

type Amazon struct {
	Client  *fetch.Client
	BaseURL string
	Wait    func(ctx context.Context, host string) error
}

const (
	AmazonBoard          = "amazon"
	amazonHost           = "www.amazon.jobs"
	amazonPageSize       = 100
	amazonStudentPages   = 15
	amazonRecentPages    = 5
	amazonStudentProgram = "studentprograms"
)

type amazonLocation struct {
	City        string `json:"normalizedCityName"`
	CountryName string `json:"normalizedCountryName"`
	CountryISO2 string `json:"countryIso2a"`
	Type        string `json:"type"`
}

type amazonJob struct {
	ID             string   `json:"id_icims"`
	Title          string   `json:"title"`
	Path           string   `json:"job_path"`
	City           string   `json:"city"`
	Location       string   `json:"location"`
	PostedDate     string   `json:"posted_date"`
	Description    string   `json:"description"`
	BasicQuals     string   `json:"basic_qualifications"`
	PreferredQuals string   `json:"preferred_qualifications"`
	Locations      []string `json:"locations"`
}

type amazonPage struct {
	Error *string     `json:"error"`
	Hits  int         `json:"hits"`
	Jobs  []amazonJob `json:"jobs"`
}

var amazonWorkplace = map[string]string{"REMOTE": "remote", "HYBRID": "hybrid", "ONSITE": "onsite"}

func (a Amazon) Host() string { return amazonHost }

func (a Amazon) withWait(wait func(ctx context.Context, host string) error) Source {
	a.Wait = wait
	return a
}

func (a Amazon) origin() string {
	if a.BaseURL != "" {
		return a.BaseURL
	}
	return "https://" + amazonHost
}

func (a Amazon) Fetch(ctx context.Context, slug, _ string) (Result, error) {
	if slug != AmazonBoard {
		return Result{Status: StatusNotFound}, nil
	}
	var pages []json.RawMessage
	var found []amazonJob
	seen := map[string]bool{}
	for _, q := range []struct {
		category string
		pages    int
	}{{amazonStudentProgram, amazonStudentPages}, {"", amazonRecentPages}} {
		for page := 0; page < q.pages; page++ {
			v := url.Values{"offset": {fmt.Sprint(page * amazonPageSize)}, "result_limit": {fmt.Sprint(amazonPageSize)}, "sort": {"recent"}}
			if q.category != "" {
				v.Set("business_category[]", q.category)
			}
			if err := waitFor(ctx, a.Wait, amazonHost); err != nil {
				return Result{Status: StatusError}, err
			}
			res, err := a.Client.Get(ctx, a.origin()+"/en/search.json?"+v.Encode(), "")
			if err != nil {
				return Result{Status: StatusError, HTTPStatus: res.Status}, err
			}
			if res.Status != http.StatusOK {
				return unexpected(res)
			}
			p, err := decode[amazonPage](res.Body)
			if err != nil {
				return Result{Status: StatusError, HTTPStatus: res.Status}, fmt.Errorf("parse: %w", err)
			}
			if p.Error != nil && *p.Error != "" {
				return Result{Status: StatusError, HTTPStatus: res.Status}, fmt.Errorf("amazon.jobs search: %s", *p.Error)
			}
			pages = append(pages, res.Body)
			added := 0
			for _, j := range p.Jobs {
				if j.ID != "" && !seen[j.ID] {
					seen[j.ID] = true
					found = append(found, j)
					added++
				}
			}
			if len(p.Jobs) < amazonPageSize || (page+1)*amazonPageSize >= p.Hits || added == 0 {
				break
			}
		}
	}
	jobs := make([]RawJob, 0, len(found))
	for _, j := range found {
		jobs = append(jobs, j.rawJob())
	}
	raw, err := json.Marshal(map[string]any{"pages": pages})
	if err != nil {
		return Result{Status: StatusError}, err
	}
	return Result{Status: StatusOK, HTTPStatus: http.StatusOK, Raw: raw, Jobs: jobs}, nil
}

func (j amazonJob) rawJob() RawJob {
	job := RawJob{
		ExternalID: j.ID,
		Title:      j.Title,
		ApplyURL:   "https://" + amazonHost + j.Path,
	}
	if t, err := time.Parse("January 2, 2006", strings.TrimSpace(j.PostedDate)); err == nil {
		job.PostedAt = &t
	}
	for _, s := range j.Locations {
		var l amazonLocation
		if json.Unmarshal([]byte(s), &l) != nil {
			continue
		}
		if place := joinPlace(l.City, l.CountryName); place != "" {
			job.Locations = append(job.Locations, place)
		}
		if job.Country == "" && len(l.CountryISO2) == 2 {
			job.Country = strings.ToUpper(l.CountryISO2)
		}
		if job.WorkplaceHint == "" {
			job.WorkplaceHint = amazonWorkplace[strings.ToUpper(l.Type)]
		}
	}
	if len(job.Locations) == 0 && j.Location != "" {
		job.Locations = []string{j.Location}
	}
	var body strings.Builder
	body.WriteString(j.Description)
	for _, part := range []struct{ title, text string }{
		{"Basic qualifications", j.BasicQuals},
		{"Preferred qualifications", j.PreferredQuals},
	} {
		if strings.TrimSpace(part.text) != "" {
			fmt.Fprintf(&body, "<h3>%s</h3><p>%s</p>", part.title, part.text)
		}
	}
	job.HTML = body.String()
	return job
}

func (a Amazon) Count(ctx context.Context, slug string) (int, error) {
	if slug != AmazonBoard {
		return 0, nil
	}
	if err := waitFor(ctx, a.Wait, amazonHost); err != nil {
		return 0, err
	}
	res, err := a.Client.Get(ctx, a.origin()+"/en/search.json?offset=0&result_limit=1&sort=recent", "")
	if err != nil {
		return 0, err
	}
	if res.Status != http.StatusOK {
		return 0, fmt.Errorf("unexpected HTTP %d", res.Status)
	}
	p, err := decode[amazonPage](res.Body)
	if err != nil {
		return 0, fmt.Errorf("parse: %w", err)
	}
	return p.Hits, nil
}
