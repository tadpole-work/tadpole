package source

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	xhtml "golang.org/x/net/html"

	"tadpole.work/tadpole/pkg/fetch"
)

type SuccessFactors struct {
	Client     *fetch.Client
	BaseURL    string
	Wait       func(ctx context.Context, host string) error
	WantDetail func(title, location string) bool
}

const SuccessFactorsMarker = "rmkcdn.successfactors.com"

const successFactorsMaxPages = 200

var (
	successFactorsJobPath = regexp.MustCompile(`^/job/[^/]+/(\d+)/?$`)
	successFactorsTotal   = regexp.MustCompile(`(?i)\bof\s*(?:<b>)?\s*([\d,.]+)\s*(?:</b>|Jobs)`)
)

func (s SuccessFactors) Host() string { return "successfactors.com" }

func (s SuccessFactors) BoardHost(slug string) string { return slug }

func (s SuccessFactors) withWait(wait func(ctx context.Context, host string) error) Source {
	s.Wait = wait
	return s
}

func (s SuccessFactors) origin(slug string) string {
	if s.BaseURL != "" {
		return s.BaseURL
	}
	return "https://" + slug
}

func (s SuccessFactors) Fetch(ctx context.Context, slug, _ string) (Result, error) {
	if !validHostname(slug) {
		return Result{Status: StatusError}, fmt.Errorf("successfactors board %q is not a careers hostname", slug)
	}
	origin := s.origin(slug)
	var pages []string
	var jobs []RawJob
	seen := map[string]bool{}
	total := -1
	for page, start := 0, 0; page < successFactorsMaxPages && (total < 0 || start < total); page++ {
		res, err := getPage(ctx, s.Client, s.Wait, slug, fmt.Sprintf("%s/search/?q=&sortColumn=referencedate&sortDirection=desc&startrow=%d", origin, start))
		if err != nil {
			return Result{Status: StatusError, HTTPStatus: res.Status}, err
		}
		if res.Status == http.StatusNotFound || res.Status == http.StatusGone {
			if page == 0 {
				return notFound(res), nil
			}
			break
		}
		if res.Status != http.StatusOK {
			return unexpected(res)
		}
		if page == 0 && !strings.Contains(string(res.Body), SuccessFactorsMarker) {
			return Result{Status: StatusNotFound, HTTPStatus: res.Status}, nil
		}
		pages = append(pages, string(res.Body))
		rows, err := parseSuccessFactorsRows(res.Body, origin)
		if err != nil {
			return Result{Status: StatusError, HTTPStatus: res.Status}, fmt.Errorf("parse: %w", err)
		}
		added := 0
		for _, j := range rows {
			if !seen[j.ExternalID] {
				seen[j.ExternalID] = true
				jobs = append(jobs, j)
				added++
			}
		}
		if added == 0 {
			break
		}
		start += len(rows)
		if m := successFactorsTotal.FindSubmatch(res.Body); m != nil {
			if n, err := strconv.Atoi(strings.NewReplacer(",", "", ".", "").Replace(string(m[1]))); err == nil {
				total = n
			}
		}
	}
	details := map[string]string{}
	for i := range jobs {
		j := &jobs[i]
		if workdaySenior.MatchString(j.Title) || (s.WantDetail != nil && !s.WantDetail(j.Title, strings.Join(j.Locations, "; "))) {
			continue
		}
		page, err := url.Parse(j.ApplyURL)
		if err != nil {
			continue
		}
		res, err := getPage(ctx, s.Client, s.Wait, slug, origin+page.EscapedPath())
		if err != nil {
			return Result{Status: StatusError}, err
		}
		if res.Status != http.StatusOK {
			continue
		}
		if applySuccessFactorsDetail(j, res.Body) {
			details[j.ExternalID] = string(res.Body)
		}
	}
	return pageResult(pages, details, jobs)
}

func parseSuccessFactorsRows(body []byte, origin string) ([]RawJob, error) {
	doc, err := parseHTML(body)
	if err != nil {
		return nil, err
	}
	base, err := url.Parse(origin)
	if err != nil {
		return nil, err
	}
	var jobs []RawJob
	seen := map[string]bool{}
	for _, a := range findAll(doc, func(n *xhtml.Node) bool { return n.Data == "a" && hasClass(n, "jobTitle-link") }) {
		href, err := url.Parse(attr(a, "href"))
		if err != nil {
			continue
		}
		m := successFactorsJobPath.FindStringSubmatch(href.Path)
		title := textOf(a)
		if m == nil || seen[m[1]] || title == "" {
			continue
		}
		seen[m[1]] = true
		job := RawJob{ExternalID: m[1], Title: title, ApplyURL: base.ResolveReference(&url.URL{Path: href.Path, RawPath: href.RawPath}).String()}
		row := ancestor(a, func(n *xhtml.Node) bool { return hasClass(n, "data-row") || hasClass(n, "job-tile") })
		if row != nil {
			if loc := successFactorsLocation(row); loc != "" {
				job.Locations = []string{loc}
			}
			if d := textOf(findFirst(row, func(n *xhtml.Node) bool { return hasClass(n, "jobDate") })); d != "" {
				job.PostedAt = parseLooseTime(d)
			}
		}
		jobs = append(jobs, job)
	}
	return jobs, nil
}

func successFactorsLocation(row *xhtml.Node) string {
	if n := findFirst(row, func(n *xhtml.Node) bool { return hasClass(n, "jobLocation") }); n != nil {
		return textOf(n)
	}
	for _, field := range []string{"location", "city"} {
		suffix := "-section-" + field + "-value"
		if n := findFirst(row, func(n *xhtml.Node) bool {
			return n.Type == xhtml.ElementNode && strings.HasSuffix(attr(n, "id"), suffix)
		}); n != nil {
			return textOf(n)
		}
	}
	return ""
}

func applySuccessFactorsDetail(j *RawJob, body []byte) bool {
	doc, err := parseHTML(body)
	if err != nil {
		return false
	}
	prop := func(name string) *xhtml.Node {
		return findFirst(doc, func(n *xhtml.Node) bool { return n.Type == xhtml.ElementNode && attr(n, "itemprop") == name })
	}
	desc := prop("description")
	if desc == nil {
		return false
	}
	j.HTML = innerHTML(desc)
	if t := textOf(prop("title")); t != "" {
		j.Title = t
	}
	if n := prop("datePosted"); n != nil {
		if t := parseLooseTime(attr(n, "content")); t != nil {
			j.PostedAt = t
		}
	}
	if n := prop("validThrough"); n != nil {
		j.Deadline = parseLooseTime(attr(n, "content"))
	}
	if n := prop("addressCountry"); n != nil {
		if cc := attr(n, "content"); len(cc) == 2 && strings.ToUpper(cc) == cc {
			j.Country = cc
		}
	}
	return true
}
