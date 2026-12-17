package source

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	xhtml "golang.org/x/net/html"

	"tadpole.work/tadpole/pkg/fetch"
)

type Avature struct {
	Client     *fetch.Client
	BaseURL    string
	Wait       func(ctx context.Context, host string) error
	WantDetail func(title, location string) bool
}

const avatureMaxPages = 200

var (
	avaturePortal = regexp.MustCompile(`^([A-Za-z]{2}_[A-Za-z]{2}/)?[A-Za-z0-9_-]{1,64}$`)
	avatureJob    = regexp.MustCompile(`/JobDetail/(?:[^/?#]*/)?([0-9]+)(?:[/?#]|$)`)
)

type avatureBoard struct{ host, portal string }

func parseAvatureSlug(slug string) (avatureBoard, error) {
	host, portal, ok := strings.Cut(slug, "/")
	if !ok || !validHostname(host) || !avaturePortal.MatchString(portal) {
		return avatureBoard{}, fmt.Errorf("avature slug %q is not host/portal", slug)
	}
	return avatureBoard{strings.ToLower(host), portal}, nil
}

func (s Avature) Host() string { return "avature.net" }

func (s Avature) BoardHost(slug string) string {
	if b, err := parseAvatureSlug(slug); err == nil {
		return b.host
	}
	return s.Host()
}

func (s Avature) withWait(wait func(ctx context.Context, host string) error) Source {
	s.Wait = wait
	return s
}

func (s Avature) origin(b avatureBoard) string {
	if s.BaseURL != "" {
		return s.BaseURL
	}
	return "https://" + b.host
}

func (s Avature) Fetch(ctx context.Context, slug, _ string) (Result, error) {
	b, err := parseAvatureSlug(slug)
	if err != nil {
		return Result{Status: StatusError}, err
	}
	origin := s.origin(b)
	search := origin + "/" + b.portal + "/SearchJobs/"
	var pages []string
	var jobs []RawJob
	seen := map[string]bool{}
	for page := 0; page < avatureMaxPages; page++ {
		res, err := getPage(ctx, s.Client, s.Wait, b.host, fmt.Sprintf("%s?jobOffset=%d", search, len(jobs)))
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
		doc, err := parseHTML(res.Body)
		if err != nil {
			return Result{Status: StatusError, HTTPStatus: res.Status}, fmt.Errorf("parse: %w", err)
		}
		pages = append(pages, string(res.Body))
		added := 0
		for _, j := range parseAvatureCards(doc, "https://"+b.host) {
			if !seen[j.ExternalID] {
				seen[j.ExternalID] = true
				jobs = append(jobs, j)
				added++
			}
		}
		if added == 0 {
			break
		}
	}
	details := map[string]string{}
	for i := range jobs {
		j := &jobs[i]
		if workdaySenior.MatchString(j.Title) || (s.WantDetail != nil && !s.WantDetail(j.Title, strings.Join(j.Locations, "; "))) {
			continue
		}
		res, err := getPage(ctx, s.Client, s.Wait, b.host, rebase(origin, j.ApplyURL))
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
		details[j.ExternalID] = string(res.Body)
		applyAvatureDetail(j, doc)
	}
	return pageResult(pages, details, jobs)
}

func parseAvatureCards(doc *xhtml.Node, origin string) []RawJob {
	var jobs []RawJob
	for _, card := range findAll(doc, func(n *xhtml.Node) bool { return hasClass(n, "article--result") }) {
		a := findFirst(card, func(n *xhtml.Node) bool {
			return n.Type == xhtml.ElementNode && n.Data == "a" && avatureJob.MatchString(attr(n, "href"))
		})
		if a == nil {
			continue
		}
		title := textOf(a)
		if title == "" {
			continue
		}
		apply, err := url.Parse(origin + "/")
		if err != nil {
			continue
		}
		if apply, err = apply.Parse(attr(a, "href")); err != nil {
			continue
		}
		job := RawJob{ExternalID: avatureJob.FindStringSubmatch(apply.Path)[1], Title: title, ApplyURL: apply.String()}
		if loc := textOf(findFirst(card, func(n *xhtml.Node) bool { return hasClass(n, "list-item-location") })); loc != "" {
			job.Locations = []string{loc}
		}
		jobs = append(jobs, job)
	}
	return jobs
}

func applyAvatureDetail(j *RawJob, doc *xhtml.Node) {
	var parts []string
	for _, field := range findAll(doc, func(n *xhtml.Node) bool { return hasClass(n, "article__content__view__field") }) {
		label := textOf(findFirst(field, func(n *xhtml.Node) bool { return hasClass(n, "article__content__view__field__label") }))
		value := findFirst(field, func(n *xhtml.Node) bool { return hasClass(n, "article__content__view__field__value") })
		if value == nil {
			continue
		}
		if hasClass(field, "field--rich-text") {
			if body := innerHTML(value); body != "" {
				parts = append(parts, body)
			}
			continue
		}
		if len(j.Locations) == 0 && strings.EqualFold(label, "location") {
			if loc := textOf(value); loc != "" {
				j.Locations = []string{loc}
			}
		}
	}
	if len(parts) > 0 {
		j.HTML = strings.Join(parts, "\n")
	}
	if p, ok := jsonLDPosting(doc); ok {
		applyJobPosting(j, p)
	}
}
