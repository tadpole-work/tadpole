package source

import (
	"context"
	"net/url"
	"strings"

	"tadpole.work/tadpole/pkg/fetch"
)

type Workable struct {
	Client  *fetch.Client
	BaseURL string
}

type workableBoard struct {
	Jobs []struct {
		Title       string `json:"title"`
		Shortcode   string `json:"shortcode"`
		URL         string `json:"url"`
		Telecommute bool   `json:"telecommuting"`
		PublishedOn string `json:"published_on"`
		City        string `json:"city"`
		Country     string `json:"country"`
		Description string `json:"description"`
		Locations   []struct {
			City    string `json:"city"`
			Region  string `json:"region"`
			Country string `json:"country"`
			Hidden  bool   `json:"hidden"`
		} `json:"locations"`
	} `json:"jobs"`
}

func (w Workable) Host() string { return hostOf(w.BaseURL) }

func (w Workable) Fetch(ctx context.Context, slug, etag string) (Result, error) {
	u := w.BaseURL + "/api/v1/widget/accounts/" + url.PathEscape(slug) + "?details=true"
	return get(ctx, w.Client, u, etag, func(b []byte) ([]RawJob, error) {
		board, err := decode[workableBoard](b)
		if err != nil {
			return nil, err
		}
		jobs := make([]RawJob, 0, len(board.Jobs))
		for _, j := range board.Jobs {
			var locs []string
			for _, l := range j.Locations {
				if !l.Hidden {
					locs = append(locs, joinPlace(l.City, l.Region, l.Country))
				}
			}
			if len(locs) == 0 {
				locs = []string{joinPlace(j.City, "", j.Country)}
			}
			hint := ""
			if j.Telecommute {
				hint = "remote"
			}
			jobs = append(jobs, RawJob{
				ExternalID:    j.Shortcode,
				Title:         j.Title,
				Locations:     locs,
				WorkplaceHint: hint,
				ApplyURL:      j.URL,
				HTML:          j.Description,
				PostedAt:      parseDate(j.PublishedOn),
			})
		}
		return jobs, nil
	})
}

func joinPlace(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" && !strings.EqualFold(p, lastOf(out)) {
			out = append(out, p)
		}
	}
	return strings.Join(out, ", ")
}

func lastOf(s []string) string {
	if len(s) == 0 {
		return ""
	}
	return s[len(s)-1]
}
