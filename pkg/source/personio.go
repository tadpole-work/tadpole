package source

import (
	"context"
	"encoding/xml"
	"fmt"
	"html"
	"regexp"
	"slices"
	"strings"

	"tadpole.work/tadpole/pkg/fetch"
)

type Personio struct {
	Client  *fetch.Client
	BaseURL string
}

type personioFeed struct {
	Positions []struct {
		ID           string   `xml:"id"`
		Name         string   `xml:"name"`
		Office       string   `xml:"office"`
		Additional   []string `xml:"additionalOffices>office"`
		CreatedAt    string   `xml:"createdAt"`
		ApplyURL     string   `xml:"applyUrl"`
		Descriptions []struct {
			Name  string `xml:"name"`
			Value string `xml:"value"`
		} `xml:"jobDescriptions>jobDescription"`
	} `xml:"position"`
}

var subdomain = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func validSubdomain(s string) bool { return subdomain.MatchString(s) }

func validHostname(s string) bool {
	labels := strings.Split(s, ".")
	if len(labels) < 2 || len(s) > 253 {
		return false
	}
	for _, l := range labels {
		if !subdomain.MatchString(l) {
			return false
		}
	}
	return true
}

func (p Personio) Host() string { return "jobs.personio.de" }

func (p Personio) BoardHost(slug string) string { return slug + ".jobs.personio.de" }

func (p Personio) origin(slug string) string {
	if p.BaseURL != "" {
		return p.BaseURL + "/" + slug
	}
	return "https://" + slug + ".jobs.personio.de"
}

func (p Personio) Fetch(ctx context.Context, slug, etag string) (Result, error) {
	if !validSubdomain(slug) {
		return Result{Status: StatusError}, fmt.Errorf("personio slug %q is not a subdomain", slug)
	}
	origin := p.origin(slug)
	res, err := get(ctx, p.Client, origin+"/xml", etag, func(b []byte) ([]RawJob, error) { return parsePersonio(b, origin) })
	if err != nil || res.Status != StatusOK || !slices.ContainsFunc(res.Jobs, func(j RawJob) bool { return j.HTML == "" }) {
		return res, err
	}
	english, err := get(ctx, p.Client, origin+"/xml?language=en", "", func(b []byte) ([]RawJob, error) { return parsePersonio(b, origin) })
	if err != nil || english.Status != StatusOK {
		return res, nil
	}
	byID := map[string]RawJob{}
	for _, j := range english.Jobs {
		byID[j.ExternalID] = j
	}
	for i, j := range res.Jobs {
		if en, ok := byID[j.ExternalID]; ok && j.HTML == "" {
			res.Jobs[i].HTML, res.Jobs[i].Title = en.HTML, en.Title
		}
	}
	return res, nil
}

func parsePersonio(b []byte, origin string) ([]RawJob, error) {
	var feed personioFeed
	if err := xml.Unmarshal(b, &feed); err != nil {
		return nil, err
	}
	jobs := make([]RawJob, 0, len(feed.Positions))
	for _, pos := range feed.Positions {
		var body strings.Builder
		for _, d := range pos.Descriptions {
			fmt.Fprintf(&body, "<h3>%s</h3>%s", html.EscapeString(d.Name), strings.TrimSpace(d.Value))
		}
		locs := append([]string{pos.Office}, pos.Additional...)
		hint := ""
		if strings.EqualFold(pos.Office, "remote") {
			hint = "remote"
		}
		apply := pos.ApplyURL
		if apply == "" {
			apply = origin + "/job/" + pos.ID
		}
		jobs = append(jobs, RawJob{
			ExternalID:    pos.ID,
			Title:         pos.Name,
			Locations:     locs,
			WorkplaceHint: hint,
			ApplyURL:      apply,
			HTML:          body.String(),
			PostedAt:      parseTime(pos.CreatedAt),
		})
	}
	return jobs, nil
}
