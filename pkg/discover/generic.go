package discover

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"tadpole.work/tadpole/pkg/source"
)

const (
	genericCheckPages = 10
	minHeuristicJobs  = 10
)

func (d Discoverer) generic(ctx context.Context, page *url.URL) (Found, error) {
	src, err := d.Sources.Get(source.GenericATS)
	if err != nil {
		return Found{}, err
	}
	if g, ok := src.(source.Generic); ok {
		g.MaxPages = genericCheckPages
		src = g
	}
	slug, err := source.GenericBoard(page.String())
	if err != nil {
		return Found{}, fmt.Errorf("%w: %w", ErrNotFound, err)
	}
	b := Board{source.GenericATS, slug}
	res, err := src.Fetch(ctx, b.BoardSlug, "")
	switch {
	case err != nil:
		return Found{}, fmt.Errorf("%w: %s: %w", ErrNotFound, page, err)
	case res.Status != source.StatusOK || !slices.ContainsFunc(res.Jobs, func(j source.RawJob) bool { return !j.ListedOnly }):
		return Found{}, fmt.Errorf("%w: no job postings on %s", ErrNotFound, page)
	}
	structured := slices.ContainsFunc(res.Jobs, func(j source.RawJob) bool { return !j.Heuristic && !j.ListedOnly })
	return Found{Board: b, Jobs: len(res.Jobs), Heuristic: !structured}, nil
}

func notFoundOnPage(page *url.URL, slugs []string, generic Found, genericErr, probeErr error) error {
	var why []string
	if genericErr == nil && generic.Jobs < minHeuristicJobs {
		why = append(why, fmt.Sprintf("%s links to only %d job-like pages and has no structured job data; tadpole needs at least %d to trust a page like that, "+
			"so this is probably a landing page: pass the page that lists every opening", page, generic.Jobs, minHeuristicJobs))
	}
	if probeErr != nil {
		why = append(why, strings.TrimPrefix(probeErr.Error(), ErrNotFound.Error()+": "))
	} else {
		why = append(why, "no board with open jobs for "+strings.Join(slugs, " or "))
	}
	return fmt.Errorf("%w: %s", ErrNotFound, strings.Join(why, "; "))
}

type onceRenderer struct {
	inner source.Renderer
	pages map[string]rendered
}

type rendered struct {
	body []byte
	err  error
}

func (o onceRenderer) Render(ctx context.Context, pageURL string) ([]byte, error) {
	if r, ok := o.pages[pageURL]; ok {
		return r.body, r.err
	}
	body, err := o.inner.Render(ctx, pageURL)
	if ctx.Err() == nil {
		o.pages[pageURL] = rendered{body, err}
	}
	return body, err
}

func renderOnce(sources source.Registry) source.Registry {
	g, ok := sources[source.GenericATS].(source.Generic)
	if !ok || g.Render == nil {
		return sources
	}
	out := maps.Clone(sources)
	g.Render = onceRenderer{inner: g.Render, pages: map[string]rendered{}}
	out[source.GenericATS] = g
	return out
}
