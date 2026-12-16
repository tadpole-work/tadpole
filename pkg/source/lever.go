package source

import (
	"context"
	"net/url"
	"strings"
	"time"

	"tadpole.work/tadpole/pkg/fetch"
)

type Lever struct {
	Client  *fetch.Client
	BaseURL string
}

type leverPosting struct {
	ID            string `json:"id"`
	Text          string `json:"text"`
	HostedURL     string `json:"hostedUrl"`
	ApplyURL      string `json:"applyUrl"`
	CreatedAt     int64  `json:"createdAt"`
	WorkplaceType string `json:"workplaceType"`
	Country       string `json:"country"`
	Description   string `json:"description"`
	Additional    string `json:"additional"`
	Lists         []struct {
		Text    string `json:"text"`
		Content string `json:"content"`
	} `json:"lists"`
	Categories struct {
		Location     string   `json:"location"`
		AllLocations []string `json:"allLocations"`
	} `json:"categories"`
	SalaryDescription string `json:"salaryDescriptionPlain"`
}

func (l Lever) Host() string { return hostOf(l.BaseURL) }

func (l Lever) Fetch(ctx context.Context, slug, etag string) (Result, error) {
	u := l.BaseURL + "/v0/postings/" + url.PathEscape(slug) + "?mode=json"
	return get(ctx, l.Client, u, etag, func(b []byte) ([]RawJob, error) {
		postings, err := decode[[]leverPosting](b)
		if err != nil {
			return nil, err
		}
		jobs := make([]RawJob, 0, len(postings))
		for _, p := range postings {
			var desc strings.Builder
			desc.WriteString(p.Description)
			for _, list := range p.Lists {
				desc.WriteString("<h3>")
				desc.WriteString(list.Text)
				desc.WriteString("</h3><ul>")
				desc.WriteString(list.Content)
				desc.WriteString("</ul>")
			}
			desc.WriteString(p.Additional)

			locs := p.Categories.AllLocations
			if len(locs) == 0 {
				locs = []string{p.Categories.Location}
			}
			var posted *time.Time
			if p.CreatedAt > 0 {
				t := time.UnixMilli(p.CreatedAt).UTC()
				posted = &t
			}
			jobs = append(jobs, RawJob{
				ExternalID:    p.ID,
				Title:         p.Text,
				Locations:     locs,
				WorkplaceHint: p.WorkplaceType,
				ApplyURL:      p.HostedURL,
				HTML:          desc.String(),
				PostedAt:      posted,
				SalaryText:    p.SalaryDescription,
				Country:       strings.ToUpper(p.Country),
			})
		}
		return jobs, nil
	})
}
