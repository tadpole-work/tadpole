package discover

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"tadpole.work/tadpole/pkg/fetch"
	"tadpole.work/tadpole/pkg/source"
)

type Board struct {
	ATS       string
	BoardSlug string
}

type Found struct {
	Board
	Jobs    int
	Guessed bool
}

var (
	ErrNotFound      = errors.New("no supported job board found")
	workdayHost      = regexp.MustCompile(`^([a-z0-9-]+)\.(wd\d+)\.myworkdayjobs\.com$`)
	workdayLocale    = regexp.MustCompile(`^[a-z]{2}-[A-Z]{2}$`)
	slugPattern      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)
	label            = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	probeOrder       = []string{"greenhouse", "lever", "ashby", "workable", "recruitee", "teamtailor", "personio"}
	greenhouseHosts  = map[string]bool{"boards.greenhouse.io": true, "job-boards.greenhouse.io": true, "job-boards.eu.greenhouse.io": true}
	singleSlugBoards = map[string]string{
		"jobs.lever.co": "lever", "jobs.eu.lever.co": "lever", "jobs.ashbyhq.com": "ashby", "apply.workable.com": "workable",
		"jobs.smartrecruiters.com": "smartrecruiters", "careers.smartrecruiters.com": "smartrecruiters",
	}
	subdomainBoards = map[string]string{
		".recruitee.com": "recruitee", ".teamtailor.com": "teamtailor", ".jobs.personio.de": "personio", ".jobs.personio.com": "personio",
	}
	reservedLabels = map[string]bool{"www": true, "app": true, "api": true, "career": true, "careers": true, "jobs": true, "j": true}
	boardLink      = regexp.MustCompile(`(?i)(?:https?:)?//[a-z0-9.-]+\.(?:greenhouse\.io|lever\.co|ashbyhq\.com|myworkdayjobs\.com|workable\.com|smartrecruiters\.com|teamtailor\.com|recruitee\.com|personio\.(?:de|com))(?:[/?][^"'\s<>\\)]*)?`)
	pagePrefixes   = []string{"www", "careers", "career", "jobs", "karriere", "join", "work"}
	secondLevel    = map[string]bool{"co": true, "com": true, "org": true, "ac": true, "gov": true, "net": true}
)

func FromURL(raw string) (Board, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return Board{}, false
	}
	host := strings.ToLower(u.Hostname())
	segments := strings.FieldsFunc(u.Path, func(r rune) bool { return r == '/' })
	first := func() (string, bool) {
		if len(segments) == 0 || !slugPattern.MatchString(segments[0]) || reservedLabels[strings.ToLower(segments[0])] {
			return "", false
		}
		return segments[0], true
	}
	switch {
	case greenhouseHosts[host]:
		if slug := u.Query().Get("for"); slug != "" && slugPattern.MatchString(slug) {
			return Board{"greenhouse", slug}, true
		}
		if slug, ok := first(); ok && slug != "embed" {
			return Board{"greenhouse", slug}, true
		}
	case host == "boards-api.greenhouse.io":
		if len(segments) >= 3 && segments[0] == "v1" && segments[1] == "boards" {
			return Board{"greenhouse", segments[2]}, true
		}
	case singleSlugBoards[host] != "":
		if slug, ok := first(); ok {
			return Board{singleSlugBoards[host], slug}, true
		}
	case workdayHost.MatchString(host):
		m := workdayHost.FindStringSubmatch(host)
		if len(segments) > 0 && workdayLocale.MatchString(segments[0]) {
			segments = segments[1:]
		}
		if len(segments) > 0 && slugPattern.MatchString(segments[0]) {
			return Board{"workday", m[1] + "/" + m[2] + "/" + segments[0]}, true
		}
	}
	for suffix, ats := range subdomainBoards {
		sub := strings.TrimSuffix(host, suffix)
		if sub != host && label.MatchString(sub) && !reservedLabels[sub] {
			return Board{ats, sub}, true
		}
	}
	return Board{}, false
}

type Discoverer struct {
	Sources source.Registry
	Pages   *fetch.Client
	Workday *fetch.Client
}

func Discover(ctx context.Context, sources source.Registry, input string) (Found, error) {
	return Discoverer{Sources: sources, Pages: fetch.NewPublic()}.Discover(ctx, input)
}

func DiscoverWith(ctx context.Context, sources source.Registry, workday *fetch.Client, input string) (Found, error) {
	return Discoverer{Sources: sources, Pages: fetch.NewPublic(), Workday: workday}.Discover(ctx, input)
}

func (d Discoverer) Discover(ctx context.Context, input string) (Found, error) {
	input = strings.TrimSpace(input)
	if b, ok := FromURL(input); ok {
		return verify(ctx, d.Sources, b, false)
	}
	page, ok := pageURL(input)
	if !ok {
		if !slugPattern.MatchString(input) && !looksLikeName(input) {
			return Found{}, fmt.Errorf("%w: %q is neither a careers URL nor a board slug", ErrNotFound, input)
		}
		if found, err := d.probe(ctx, SlugCandidates(input)); err == nil {
			return found, nil
		}
		return d.resolveWorkday(ctx, SlugCandidates(input))
	}
	if d.Pages != nil {
		if found, err := d.fromPage(ctx, page); err == nil {
			return found, nil
		}
	}
	slugs := slugsFromHost(page.Hostname())
	if found, err := d.probe(ctx, slugs); err == nil {
		found.Guessed = true
		return found, nil
	}
	if found, err := d.resolveWorkday(ctx, slugs); err == nil {
		return found, nil
	}
	return Found{}, fmt.Errorf("%w: no board with open jobs for %s", ErrNotFound, strings.Join(slugs, " or "))
}

func (d Discoverer) resolveWorkday(ctx context.Context, slugs []string) (Found, error) {
	if d.Workday == nil {
		return Found{}, fmt.Errorf("%w: no Workday board for %s", ErrNotFound, strings.Join(slugs, " or "))
	}
	for _, slug := range slugs {
		sites, err := ResolveWorkday(ctx, d.Workday, slug)
		if ctx.Err() != nil {
			return Found{}, ctx.Err()
		}
		if err != nil {
			continue
		}
		ordered := append([]WorkdaySite{}, sites...)
		slices.SortStableFunc(ordered, func(a, b WorkdaySite) int {
			if a.CrawlAllowed != b.CrawlAllowed {
				if a.CrawlAllowed {
					return -1
				}
				return 1
			}
			return 0
		})
		var best Found
		for _, s := range ordered {
			found, err := verify(ctx, d.Sources, Board{"workday", s.BoardSlug()}, true)
			if ctx.Err() != nil {
				return Found{}, ctx.Err()
			}
			if err == nil && found.Jobs > best.Jobs {
				best = found
				best.Guessed = true
			}
		}
		if best.Jobs > 0 {
			return best, nil
		}
	}
	return Found{}, fmt.Errorf("%w: no Workday board with open jobs for %s", ErrNotFound, strings.Join(slugs, " or "))
}

func looksLikeName(input string) bool {
	if input == "" || len(input) > 80 {
		return false
	}
	hasLetter := false
	for _, r := range input {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
			hasLetter = true
		case r == ' ' || r == '-' || r == '_' || r == '&' || (r >= '0' && r <= '9') || r == '.':
		default:
			return false
		}
	}
	return hasLetter
}

func pageURL(input string) (*url.URL, bool) {
	if !strings.Contains(input, "://") {
		if !strings.Contains(input, ".") || strings.ContainsAny(input, " \t") {
			return nil, false
		}
		input = "https://" + input
	}
	u, err := url.Parse(input)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || !strings.Contains(u.Hostname(), ".") {
		return nil, false
	}
	return u, true
}

func (d Discoverer) fromPage(ctx context.Context, page *url.URL) (Found, error) {
	res, err := d.Pages.GetPage(ctx, page.String())
	if err != nil {
		return Found{}, err
	}
	if res.Status != http.StatusOK {
		return Found{}, fmt.Errorf("%w: %s answered HTTP %d", ErrNotFound, page.Host, res.Status)
	}
	for _, b := range BoardsIn(res.Body, page.Hostname()) {
		if found, err := verify(ctx, d.Sources, b, true); err == nil {
			return found, nil
		}
	}
	return Found{}, fmt.Errorf("%w on %s", ErrNotFound, page)
}

func BoardsIn(body []byte, host string) []Board {
	text := strings.ReplaceAll(string(body), `\/`, `/`)
	var out []Board
	for _, link := range boardLink.FindAllString(text, 200) {
		if strings.HasPrefix(link, "//") {
			link = "https:" + link
		}
		if b, ok := FromURL(link); ok && !slices.Contains(out, b) {
			out = append(out, b)
		}
	}
	if strings.Contains(text, "teamtailor-cdn.com") {
		if b := (Board{"teamtailor", strings.ToLower(host)}); !slices.Contains(out, b) {
			out = append(out, b)
		}
	}
	return out
}

func slugsFromHost(host string) []string {
	labels := strings.Split(strings.ToLower(host), ".")
	for len(labels) > 2 && slices.Contains(pagePrefixes, labels[0]) {
		labels = labels[1:]
	}
	if len(labels) < 2 {
		return nil
	}
	name := labels[len(labels)-2]
	if len(labels) >= 3 && secondLevel[name] {
		name = labels[len(labels)-3]
	}
	slugs := []string{name}
	if plain := strings.ReplaceAll(name, "-", ""); plain != name {
		slugs = append(slugs, plain)
	}
	return slugs
}

func HostName(host string) string {
	if slugs := slugsFromHost(host); len(slugs) > 0 {
		return slugs[0]
	}
	return host
}

func (d Discoverer) probe(ctx context.Context, slugs []string) (Found, error) {
	var best Found
	for _, slug := range slugs {
		for _, ats := range probeOrder {
			found, err := verify(ctx, d.Sources, Board{ats, slug}, true)
			if ctx.Err() != nil {
				return Found{}, ctx.Err()
			}
			if err == nil && found.Jobs > best.Jobs {
				best = found
			}
		}
		if best.Jobs > 0 {
			return best, nil
		}
	}
	return Found{}, fmt.Errorf("%w: no board with open jobs for %s", ErrNotFound, strings.Join(slugs, " or "))
}

func verify(ctx context.Context, sources source.Registry, b Board, needJobs bool) (Found, error) {
	src, err := sources.Get(b.ATS)
	if err != nil {
		return Found{}, err
	}
	res, err := src.Fetch(ctx, b.BoardSlug, "")
	switch {
	case res.Status == source.StatusNotFound:
		return Found{}, fmt.Errorf("%w: %s board %q", ErrNotFound, b.ATS, b.BoardSlug)
	case err != nil:
		return Found{}, fmt.Errorf("%s board %q: %w", b.ATS, b.BoardSlug, err)
	case res.Status != source.StatusOK:
		return Found{}, fmt.Errorf("%s board %q answered %s (HTTP %d)", b.ATS, b.BoardSlug, res.Status, res.HTTPStatus)
	case needJobs && len(res.Jobs) == 0:
		return Found{}, fmt.Errorf("%w: %s board %q has no open jobs", ErrNotFound, b.ATS, b.BoardSlug)
	}
	return Found{Board: b, Jobs: len(res.Jobs)}, nil
}
