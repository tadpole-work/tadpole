package source

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	xhtml "golang.org/x/net/html"

	"tadpole.work/tadpole/pkg/fetch"
)

type ICIMS struct {
	Client     *fetch.Client
	BaseURL    string
	Wait       func(ctx context.Context, host string) error
	WantDetail func(title, location string) bool
}

const icimsMaxPages = 100

var (
	icimsJobPath    = regexp.MustCompile(`/jobs/(\d+)/`)
	icimsPageCount  = regexp.MustCompile(`(?i)of\s+(\d+)\s*(?:,\s*Current Page\s*)?</span>`)
	icimsCardPlace  = regexp.MustCompile(`^([A-Z]{2})-([A-Z0-9]{1,3})-(.+)$`)
	icimsPostedName = regexp.MustCompile(`(?i)posted`)
)

func (s ICIMS) Host() string { return "icims.com" }

func (s ICIMS) BoardHost(slug string) string {
	if strings.Contains(slug, ".") {
		return slug
	}
	return slug + ".icims.com"
}

func (s ICIMS) withWait(wait func(ctx context.Context, host string) error) Source {
	s.Wait = wait
	return s
}

func (s ICIMS) origin(slug string) string {
	if s.BaseURL != "" {
		return s.BaseURL
	}
	return "https://" + s.BoardHost(slug)
}

func (s ICIMS) Fetch(ctx context.Context, slug, _ string) (Result, error) {
	if !validSubdomain(slug) && !validHostname(slug) {
		return Result{Status: StatusError}, fmt.Errorf("icims board %q is neither a subdomain nor a careers hostname", slug)
	}
	host, origin := s.BoardHost(slug), s.origin(slug)
	var pages []string
	var jobs []RawJob
	seen := map[string]bool{}
	total := 1
	for page := 0; page < total && page < icimsMaxPages; page++ {
		res, err := getPage(ctx, s.Client, s.Wait, host, fmt.Sprintf("%s/jobs/search?pr=%d&in_iframe=1", origin, page))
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
		if page == 0 && !strings.Contains(string(res.Body), "iCIMS_") {
			return Result{Status: StatusNotFound, HTTPStatus: res.Status}, nil
		}
		pages = append(pages, string(res.Body))
		cards, err := parseICIMSCards(res.Body, origin)
		if err != nil {
			return Result{Status: StatusError, HTTPStatus: res.Status}, fmt.Errorf("parse: %w", err)
		}
		added := 0
		for _, j := range cards {
			if !seen[j.ExternalID] {
				seen[j.ExternalID] = true
				jobs = append(jobs, j)
				added++
			}
		}
		if added == 0 {
			break
		}
		if m := icimsPageCount.FindSubmatch(res.Body); m != nil {
			total, _ = strconv.Atoi(string(m[1]))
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
		res, err := getPage(ctx, s.Client, s.Wait, host, origin+page.EscapedPath()+"?in_iframe=1")
		if err != nil {
			return Result{Status: StatusError}, err
		}
		if res.Status != http.StatusOK {
			continue
		}
		doc, err := parseHTML(res.Body)
		if err != nil {
			continue
		}
		p, ok := jsonLDPosting(doc)
		if !ok {
			continue
		}
		details[j.ExternalID] = string(res.Body)
		applyJobPosting(j, p)
	}
	return pageResult(pages, details, jobs)
}

func applyJobPosting(j *RawJob, p jobPosting) {
	if t := strings.TrimSpace(p.Title); t != "" {
		j.Title = t
	}
	if p.Description != "" {
		j.HTML = p.Description
	}
	if locs, cc := p.locations(); len(locs) > 0 {
		j.Locations = locs
		if cc != "" {
			j.Country = cc
		}
	}
	if strings.EqualFold(p.JobLocationType, "TELECOMMUTE") {
		j.WorkplaceHint = "remote"
	}
	if t := parseLooseTime(p.DatePosted); t != nil {
		j.PostedAt = t
	}
	if t := parseLooseTime(p.ValidThrough); t != nil {
		j.Deadline = t
	}
}

func parseICIMSCards(body []byte, origin string) ([]RawJob, error) {
	doc, err := parseHTML(body)
	if err != nil {
		return nil, err
	}
	var jobs []RawJob
	seen := map[string]bool{}
	for _, a := range findAll(doc, func(n *xhtml.Node) bool {
		return n.Type == xhtml.ElementNode && n.Data == "a" && icimsJobPath.MatchString(attr(n, "href"))
	}) {
		href, err := url.Parse(attr(a, "href"))
		if err != nil {
			continue
		}
		m := icimsJobPath.FindStringSubmatch(href.Path)
		if m == nil || seen[m[1]] {
			continue
		}
		title := textOf(findFirst(a, func(n *xhtml.Node) bool { return n.Type == xhtml.ElementNode && (n.Data == "h3" || n.Data == "h2") }))
		if title == "" {
			title = strings.TrimSpace(strings.TrimPrefix(textOf(a), "Title"))
		}
		if title == "" {
			continue
		}
		seen[m[1]] = true
		base, _ := url.Parse(origin)
		apply := base.ResolveReference(&url.URL{Path: href.Path, RawPath: href.RawPath})
		if href.IsAbs() {
			apply = &url.URL{Scheme: href.Scheme, Host: href.Host, Path: href.Path, RawPath: href.RawPath}
		}
		job := RawJob{ExternalID: m[1], Title: title, ApplyURL: apply.String()}
		card := ancestor(a, func(n *xhtml.Node) bool {
			return hasClass(n, "iCIMS_JobCardItem") || (n.Type == xhtml.ElementNode && n.Data == "tr")
		})
		if card != nil {
			readICIMSCard(card, &job)
		}
		jobs = append(jobs, job)
	}
	return jobs, nil
}

func readICIMSCard(card *xhtml.Node, job *RawJob) {
	for _, h := range findAll(card, func(n *xhtml.Node) bool { return hasClass(n, "header") }) {
		label := textOf(findFirst(h, func(n *xhtml.Node) bool { return hasClass(n, "field-label") }))
		if !strings.EqualFold(label, "Location") {
			continue
		}
		if loc := strings.TrimSpace(strings.TrimPrefix(textOf(h), label)); loc != "" {
			job.Locations = []string{icimsPlace(loc)}
			if m := icimsCardPlace.FindStringSubmatch(loc); m != nil {
				job.Country = m[1]
			}
		}
	}
	if d := findFirst(card, func(n *xhtml.Node) bool { return hasClass(n, "description") }); d != nil {
		if text := textOf(d); text != "" {
			job.HTML = "<p>" + html.EscapeString(text) + "</p>"
		}
	}
	for _, dl := range findAll(card, func(n *xhtml.Node) bool { return hasClass(n, "iCIMS_JobHeaderTag") }) {
		name := textOf(findFirst(dl, func(n *xhtml.Node) bool { return hasClass(n, "iCIMS_JobHeaderField") }))
		value := textOf(findFirst(dl, func(n *xhtml.Node) bool { return hasClass(n, "iCIMS_JobHeaderData") }))
		switch {
		case icimsPostedName.MatchString(name):
			job.PostedAt = parseLooseTime(value)
		case strings.EqualFold(name, "Remote") && strings.EqualFold(value, "Yes"):
			job.WorkplaceHint = "remote"
		}
	}
}

func icimsPlace(s string) string {
	if m := icimsCardPlace.FindStringSubmatch(s); m != nil {
		return joinPlace(m[3], m[2], m[1])
	}
	return s
}
