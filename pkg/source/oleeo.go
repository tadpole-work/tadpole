package source

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	xhtml "golang.org/x/net/html"

	"tadpole.work/tadpole/pkg/fetch"
)

type Oleeo struct {
	Client     *fetch.Client
	BaseURL    string
	Wait       func(ctx context.Context, host string) error
	WantDetail func(title, location string) bool
}

const oleeoMaxPages = 100

var (
	oleeoAppCentre = regexp.MustCompile(`^[a-z0-9]{1,16}$`)
	oleeoNumber    = regexp.MustCompile(`^[0-9]{1,6}$`)
	oleeoOpp       = regexp.MustCompile(`/opp/([0-9]+)-`)
	oleeoSession   = regexp.MustCompile(`/xf-[0-9a-f]+/`)
)

type oleeoBoard struct{ host, appCentre, brand, board string }

func parseOleeoSlug(slug string) (oleeoBoard, error) {
	parts := strings.Split(slug, "/")
	if len(parts) != 4 || !validHostname(parts[0]) || !oleeoAppCentre.MatchString(parts[1]) || !oleeoNumber.MatchString(parts[2]) || !oleeoNumber.MatchString(parts[3]) {
		return oleeoBoard{}, fmt.Errorf("oleeo slug %q is not host/appcentre/brand/board", slug)
	}
	return oleeoBoard{strings.ToLower(parts[0]), parts[1], parts[2], parts[3]}, nil
}

func (s Oleeo) Host() string { return "tal.net" }

func (s Oleeo) BoardHost(slug string) string {
	if b, err := parseOleeoSlug(slug); err == nil {
		return b.host
	}
	return s.Host()
}

func (s Oleeo) withWait(wait func(ctx context.Context, host string) error) Source {
	s.Wait = wait
	return s
}

func (s Oleeo) origin(b oleeoBoard) string {
	if s.BaseURL != "" {
		return s.BaseURL
	}
	return "https://" + b.host
}

func (s Oleeo) Fetch(ctx context.Context, slug, _ string) (Result, error) {
	b, err := parseOleeoSlug(slug)
	if err != nil {
		return Result{Status: StatusError}, err
	}
	origin := s.origin(b)
	board := fmt.Sprintf("%s/vx/lang-en-GB/mobile-0/appcentre-%s/brand-%s/candidate/jobboard/vacancy/%s/", origin, b.appCentre, b.brand, b.board)
	var pages []string
	var jobs []RawJob
	seen := map[string]bool{}
	next := board + "adv/"
	for page := 0; page < oleeoMaxPages && next != ""; page++ {
		res, err := getPage(ctx, s.Client, s.Wait, b.host, next)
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
		found, more := parseOleeoList(doc, "https://"+b.host)
		if page == 0 && len(found) == 0 && next != board {
			next = board
			continue
		}
		pages = append(pages, string(res.Body))
		added := 0
		for _, j := range found {
			if !seen[j.ExternalID] {
				seen[j.ExternalID] = true
				jobs = append(jobs, j)
				added++
			}
		}
		if added == 0 || more == "" {
			break
		}
		u, err := url.Parse(next)
		if err != nil {
			break
		}
		ref, err := u.Parse(more)
		if err != nil {
			break
		}
		next = rebase(origin, ref.String())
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
		applyOleeoDetail(j, doc)
	}
	return pageResult(pages, details, jobs)
}

func parseOleeoList(doc *xhtml.Node, origin string) ([]RawJob, string) {
	var jobs []RawJob
	seen := map[string]bool{}
	for _, a := range findAll(doc, func(n *xhtml.Node) bool {
		return n.Type == xhtml.ElementNode && n.Data == "a" && oleeoOpp.MatchString(attr(n, "href"))
	}) {
		href := attr(a, "href")
		id := oleeoOpp.FindStringSubmatch(href)[1]
		title := textOf(a)
		if seen[id] || title == "" {
			continue
		}
		seen[id] = true
		apply, err := url.Parse(origin + "/")
		if err != nil {
			continue
		}
		if apply, err = apply.Parse(href); err != nil {
			continue
		}
		apply.Path = oleeoSession.ReplaceAllString(apply.Path, "/")
		job := RawJob{ExternalID: id, Title: title, ApplyURL: apply.String()}
		if row := ancestor(a, func(n *xhtml.Node) bool { return n.Type == xhtml.ElementNode && n.Data == "tr" }); row != nil {
			if loc := oleeoColumn(row, "location"); loc != "" {
				job.Locations = []string{loc}
			}
			job.Deadline = oleeoTime(oleeoColumn(row, "closing"))
		}
		jobs = append(jobs, job)
	}
	var more string
	if span := findFirst(doc, func(n *xhtml.Node) bool { return hasClass(n, "next_links") }); span != nil {
		if a := findFirst(span, func(n *xhtml.Node) bool { return n.Type == xhtml.ElementNode && n.Data == "a" }); a != nil {
			more = attr(a, "href")
		}
	}
	return jobs, more
}

func oleeoColumn(row *xhtml.Node, name string) string {
	table := ancestor(row, func(n *xhtml.Node) bool { return n.Type == xhtml.ElementNode && n.Data == "table" })
	if table == nil {
		return ""
	}
	heads := findAll(table, func(n *xhtml.Node) bool { return n.Type == xhtml.ElementNode && n.Data == "th" })
	cells := findAll(row, func(n *xhtml.Node) bool { return n.Type == xhtml.ElementNode && n.Data == "td" })
	for i, h := range heads {
		if i < len(cells) && strings.Contains(strings.ToLower(textOf(h)), name) {
			return textOf(cells[i])
		}
	}
	return ""
}

func oleeoTime(s string) *time.Time {
	for _, layout := range []string{"2006/01/02 15:04 MST", "2 Jan 2006 3:04 PM -07", "2 Jan 2006 3:04 PM MST", "2 Jan 2006 15:04 MST", "02/01/2006 15:04", "2006/01/02"} {
		if t, err := time.Parse(layout, strings.TrimSpace(s)); err == nil {
			t = t.UTC()
			return &t
		}
	}
	return nil
}

func applyOleeoDetail(j *RawJob, doc *xhtml.Node) {
	var parts []string
	for _, group := range findAll(doc, func(n *xhtml.Node) bool { return hasClass(n, "form-group") }) {
		label := textOf(findFirst(group, func(n *xhtml.Node) bool { return hasClass(n, "hform_lbl_text") }))
		value := findFirst(group, func(n *xhtml.Node) bool { return hasClass(n, "form-control-static") })
		if value == nil {
			continue
		}
		if hasClass(group, "type_richtext") || hasClass(group, "htmltype-richtext") {
			if body := innerHTML(value); body != "" {
				if label != "" {
					parts = append(parts, "<h3>"+xhtml.EscapeString(label)+"</h3>")
				}
				parts = append(parts, body)
			}
			continue
		}
		if len(j.Locations) == 0 && strings.Contains(strings.ToLower(label), "location") {
			if loc := textOf(value); loc != "" {
				j.Locations = []string{loc}
			}
		}
	}
	if len(parts) > 0 {
		j.HTML = strings.Join(parts, "\n")
	}
}
