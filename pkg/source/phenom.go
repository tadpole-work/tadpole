package source

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"tadpole.work/tadpole/pkg/fetch"
)

type Phenom struct {
	Client     *fetch.Client
	BaseURL    string
	Wait       func(ctx context.Context, host string) error
	WantDetail func(title, location string) bool
}

const (
	PhenomMarker     = "cdn.phenompeople.com"
	phenomMaxPages   = 300
	phenomWidgetSize = 500
)

var (
	phenomPrefix = regexp.MustCompile(`^[A-Za-z0-9_-]{1,16}(/[A-Za-z0-9_-]{1,16}){0,2}$`)
	errNoDDO     = errors.New("page has no phApp.ddo data")
)

type phenomBoard struct{ host, prefix string }

func parsePhenomSlug(slug string) (phenomBoard, error) {
	host, prefix, _ := strings.Cut(slug, "/")
	if !validHostname(host) || (prefix != "" && !phenomPrefix.MatchString(prefix)) {
		return phenomBoard{}, fmt.Errorf("phenom slug %q is not host[/locale path]", slug)
	}
	return phenomBoard{strings.ToLower(host), prefix}, nil
}

type phenomJob struct {
	JobID            string       `json:"jobId"`
	JobSeqNo         string       `json:"jobSeqNo"`
	Title            string       `json:"title"`
	Location         string       `json:"location"`
	CityStateCountry string       `json:"cityStateCountry"`
	MultiLocation    phenomPlaces `json:"multi_location"`
	PostedDate       string       `json:"postedDate"`
	Description      string       `json:"description"`
	Teaser           string       `json:"descriptionTeaser"`
	IsRemote         any          `json:"isRemote"`
	WorkLocationType string       `json:"workLocationType"`
}

type phenomPlaces []string

func (p *phenomPlaces) UnmarshalJSON(b []byte) error {
	var names []string
	if json.Unmarshal(b, &names) == nil {
		*p = names
		return nil
	}
	var places []struct {
		City    string `json:"city"`
		State   string `json:"state"`
		Country string `json:"country"`
	}
	if json.Unmarshal(b, &places) != nil {
		*p = nil
		return nil
	}
	out := make(phenomPlaces, 0, len(places))
	for _, pl := range places {
		if place := joinPlace(pl.City, pl.State, pl.Country); place != "" {
			out = append(out, place)
		}
	}
	*p = out
	return nil
}

type phenomDDO struct {
	Search *struct {
		TotalHits int `json:"totalHits"`
		Data      struct {
			Jobs []phenomJob `json:"jobs"`
		} `json:"data"`
	} `json:"eagerLoadRefineSearch"`
	Detail *struct {
		Data struct {
			Job phenomJob `json:"job"`
		} `json:"data"`
	} `json:"jobDetail"`
}

func readPhenomDDO(body []byte) (phenomDDO, json.RawMessage, error) {
	const marker = "phApp.ddo = "
	i := bytes.Index(body, []byte(marker))
	if i < 0 {
		return phenomDDO{}, nil, errNoDDO
	}
	var raw json.RawMessage
	if err := json.NewDecoder(bytes.NewReader(body[i+len(marker):])).Decode(&raw); err != nil {
		return phenomDDO{}, nil, fmt.Errorf("phApp.ddo: %w", err)
	}
	d, err := decode[phenomDDO](raw)
	if err != nil {
		return phenomDDO{}, nil, fmt.Errorf("phApp.ddo: %w", err)
	}
	return d, raw, nil
}

type phenomWidget struct{ endpoint, host, country, locale, deviceType, refNum string }

type phenomWidgetResponse struct {
	RefineSearch struct {
		TotalHits int `json:"totalHits"`
		Data      struct {
			Jobs []phenomJob `json:"jobs"`
		} `json:"data"`
	} `json:"refineSearch"`
}

var phenomSetting = regexp.MustCompile(`"(widgetApiEndpoint|country|locale|deviceType|refNum)":"([^"]{1,200})"`)

func phenomWidgetOf(body []byte) (phenomWidget, bool) {
	i := bytes.Index(body, []byte(`"widgetApiEndpoint":"`))
	if i < 0 {
		return phenomWidget{}, false
	}
	end := min(len(body), i+600)
	var w phenomWidget
	for _, m := range phenomSetting.FindAllSubmatch(body[i:end], -1) {
		v := string(m[2])
		switch string(m[1]) {
		case "widgetApiEndpoint":
			w.endpoint = v
		case "country":
			w.country = v
		case "locale":
			w.locale = v
		case "deviceType":
			w.deviceType = v
		case "refNum":
			w.refNum = v
		}
	}
	u, err := url.Parse(w.endpoint)
	if err != nil || u.Scheme != "https" || !validHostname(u.Hostname()) || w.locale == "" {
		return phenomWidget{}, false
	}
	w.host = u.Hostname()
	return w, true
}

func (s Phenom) widgetPage(ctx context.Context, w phenomWidget, offset int) (fetch.Response, error) {
	if err := waitFor(ctx, s.Wait, w.host); err != nil {
		return fetch.Response{}, err
	}
	endpoint := w.endpoint
	if s.BaseURL != "" {
		endpoint = s.BaseURL + "/widgets"
	}
	body, err := json.Marshal(map[string]any{
		"lang": w.locale, "country": w.country, "deviceType": w.deviceType, "refNum": w.refNum,
		"pageName": "search-results", "ddoKey": "refineSearch", "sortBy": "", "subsearch": "", "keywords": "",
		"from": offset, "size": phenomWidgetSize, "jobs": true, "counts": false, "all_fields": []string{},
		"clearAll": false, "jdsource": "facets", "isSliderEnable": false, "global": true,
		"selected_fields": map[string]any{}, "siteType": "external",
	})
	if err != nil {
		return fetch.Response{}, err
	}
	return s.Client.PostJSON(ctx, endpoint, body)
}

func (s Phenom) Host() string { return "phenompeople.com" }

func (s Phenom) BoardHost(slug string) string {
	if b, err := parsePhenomSlug(slug); err == nil {
		return b.host
	}
	return s.Host()
}

func (s Phenom) withWait(wait func(ctx context.Context, host string) error) Source {
	s.Wait = wait
	return s
}

func (s Phenom) base(b phenomBoard) string {
	origin := "https://" + b.host
	if s.BaseURL != "" {
		origin = s.BaseURL
	}
	if b.prefix == "" {
		return origin + "/"
	}
	return origin + "/" + b.prefix + "/"
}

func (s Phenom) Fetch(ctx context.Context, slug, _ string) (Result, error) {
	b, err := parsePhenomSlug(slug)
	if err != nil {
		return Result{Status: StatusError}, err
	}
	base := s.base(b)
	res, err := getPage(ctx, s.Client, s.Wait, b.host, base+"search-results")
	if err != nil {
		return Result{Status: StatusError, HTTPStatus: res.Status}, err
	}
	if res.Status == http.StatusNotFound || res.Status == http.StatusGone {
		return notFound(res), nil
	}
	if res.Status != http.StatusOK {
		return unexpected(res)
	}
	d, raw, err := readPhenomDDO(res.Body)
	if errors.Is(err, errNoDDO) || (err == nil && d.Search == nil) {
		return notFound(res), nil
	}
	if err != nil {
		return Result{Status: StatusError, HTTPStatus: res.Status}, fmt.Errorf("parse: %w", err)
	}
	pages := []string{string(raw)}
	var listed []phenomJob
	seen := map[string]bool{}
	add := func(js []phenomJob) {
		for _, j := range js {
			if id := phenomID(j); id != "" && !seen[id] {
				seen[id] = true
				listed = append(listed, j)
			}
		}
	}
	add(d.Search.Data.Jobs)
	total := d.Search.TotalHits
	if w, ok := phenomWidgetOf(res.Body); ok && len(listed) < total {
		listed, seen = nil, map[string]bool{}
		for offset := 0; offset < total && offset/phenomWidgetSize < phenomMaxPages; offset += phenomWidgetSize {
			r, err := s.widgetPage(ctx, w, offset)
			if err != nil {
				return Result{Status: StatusError, HTTPStatus: r.Status}, err
			}
			if r.Status != http.StatusOK {
				return unexpected(r)
			}
			p, err := decode[phenomWidgetResponse](r.Body)
			if err != nil {
				return Result{Status: StatusError, HTTPStatus: r.Status}, fmt.Errorf("parse: %w", err)
			}
			pages = append(pages, string(r.Body))
			add(p.RefineSearch.Data.Jobs)
			if len(p.RefineSearch.Data.Jobs) == 0 {
				break
			}
		}
	} else {
		for offset := len(d.Search.Data.Jobs); offset > 0 && offset < total && len(pages) < phenomMaxPages; {
			r, err := getPage(ctx, s.Client, s.Wait, b.host, fmt.Sprintf("%ssearch-results?from=%d&s=1", base, offset))
			if err != nil {
				return Result{Status: StatusError, HTTPStatus: r.Status}, err
			}
			if r.Status != http.StatusOK {
				return unexpected(r)
			}
			pd, praw, err := readPhenomDDO(r.Body)
			if err != nil || pd.Search == nil || len(pd.Search.Data.Jobs) == 0 {
				break
			}
			pages = append(pages, string(praw))
			add(pd.Search.Data.Jobs)
			offset += len(pd.Search.Data.Jobs)
		}
	}
	details := map[string]string{}
	jobs := make([]RawJob, 0, len(listed))
	for _, l := range listed {
		job := phenomRaw(l, Phenom{}.base(b))
		if !workdaySenior.MatchString(job.Title) && (s.WantDetail == nil || s.WantDetail(job.Title, strings.Join(job.Locations, "; "))) {
			res, err := getPage(ctx, s.Client, s.Wait, b.host, base+"job/"+url.PathEscape(job.ExternalID))
			if err != nil {
				return Result{Status: StatusError}, err
			}
			if res.Status == http.StatusOK {
				if d, raw, err := readPhenomDDO(res.Body); err == nil && d.Detail != nil {
					details[job.ExternalID] = string(raw)
					full := phenomRaw(d.Detail.Data.Job, "")
					if full.HTML != "" {
						job.HTML = full.HTML
					}
					if len(full.Locations) > len(job.Locations) {
						job.Locations = full.Locations
					}
					if full.WorkplaceHint != "" {
						job.WorkplaceHint = full.WorkplaceHint
					}
				}
			}
		}
		jobs = append(jobs, job)
	}
	return pageResult(pages, details, jobs)
}

func phenomID(j phenomJob) string {
	if j.JobID != "" {
		return j.JobID
	}
	return j.JobSeqNo
}

func phenomRaw(j phenomJob, base string) RawJob {
	id := phenomID(j)
	locs := []string(j.MultiLocation)
	if len(locs) == 0 {
		for _, l := range []string{j.CityStateCountry, j.Location} {
			if l = strings.TrimSpace(l); l != "" {
				locs = []string{l}
				break
			}
		}
	}
	job := RawJob{
		ExternalID: id,
		Title:      strings.TrimSpace(j.Title),
		Locations:  locs,
		ApplyURL:   base + "job/" + url.PathEscape(id),
		HTML:       j.Description,
		PostedAt:   parseLooseTime(j.PostedDate),
	}
	switch strings.ToLower(j.WorkLocationType) {
	case "remote":
		job.WorkplaceHint = "remote"
	case "hybrid":
		job.WorkplaceHint = "hybrid"
	case "onsite", "on-site", "on site":
		job.WorkplaceHint = "onsite"
	}
	if r, ok := j.IsRemote.(bool); ok && r {
		job.WorkplaceHint = "remote"
	}
	return job
}
