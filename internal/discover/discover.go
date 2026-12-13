package discover

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"tadpole.work/tadpole/internal/source"
)

type Board struct {
	ATS       string
	BoardSlug string
}

type Found struct {
	Board
	Jobs int
}

var (
	ErrNotFound      = errors.New("no supported job board found")
	workdayHost      = regexp.MustCompile(`^([a-z0-9-]+)\.(wd\d+)\.myworkdayjobs\.com$`)
	workdayLocale    = regexp.MustCompile(`^[a-z]{2}-[A-Z]{2}$`)
	slugPattern      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)
	probeOrder       = []string{"greenhouse", "lever", "ashby"}
	greenhouseHosts  = map[string]bool{"boards.greenhouse.io": true, "job-boards.greenhouse.io": true, "job-boards.eu.greenhouse.io": true}
	singleSlugBoards = map[string]string{"jobs.lever.co": "lever", "jobs.ashbyhq.com": "ashby"}
)

func FromURL(raw string) (Board, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return Board{}, false
	}
	host := strings.ToLower(u.Hostname())
	segments := strings.FieldsFunc(u.Path, func(r rune) bool { return r == '/' })
	first := func() (string, bool) {
		if len(segments) == 0 || !slugPattern.MatchString(segments[0]) {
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
	return Board{}, false
}

func Discover(ctx context.Context, sources source.Registry, input string) (Found, error) {
	if b, ok := FromURL(input); ok {
		return verify(ctx, sources, b)
	}
	slug := strings.TrimSpace(input)
	if !slugPattern.MatchString(slug) {
		return Found{}, fmt.Errorf("%w: %q is neither a supported careers URL nor a board slug", ErrNotFound, input)
	}
	for _, ats := range probeOrder {
		found, err := verify(ctx, sources, Board{ats, slug})
		if err == nil {
			return found, nil
		}
		if !errors.Is(err, ErrNotFound) {
			return Found{}, err
		}
	}
	return Found{}, fmt.Errorf("%w: %q is not a Greenhouse, Lever or Ashby board", ErrNotFound, slug)
}

func verify(ctx context.Context, sources source.Registry, b Board) (Found, error) {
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
	}
	return Found{Board: b, Jobs: len(res.Jobs)}, nil
}
