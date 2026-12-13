package source

import (
	"context"
	"html"
	"net/url"
	"strconv"

	"tadpole.work/tadpole/internal/fetch"
)

type Greenhouse struct {
	Client  *fetch.Client
	BaseURL string
}

type greenhouseBoard struct {
	Jobs []struct {
		ID                  int64  `json:"id"`
		Title               string `json:"title"`
		AbsoluteURL         string `json:"absolute_url"`
		Content             string `json:"content"`
		FirstPublished      string `json:"first_published"`
		UpdatedAt           string `json:"updated_at"`
		ApplicationDeadline string `json:"application_deadline"`
		Location            struct {
			Name string `json:"name"`
		} `json:"location"`
		Offices []struct {
			Name     string `json:"name"`
			Location string `json:"location"`
		} `json:"offices"`
	} `json:"jobs"`
}

func (g Greenhouse) Host() string { return hostOf(g.BaseURL) }

func (g Greenhouse) Fetch(ctx context.Context, slug, etag string) (Result, error) {
	u := g.BaseURL + "/v1/boards/" + url.PathEscape(slug) + "/jobs?content=true"
	return get(ctx, g.Client, u, etag, func(b []byte) ([]RawJob, error) {
		board, err := decode[greenhouseBoard](b)
		if err != nil {
			return nil, err
		}
		jobs := make([]RawJob, 0, len(board.Jobs))
		for _, j := range board.Jobs {
			locs := []string{j.Location.Name}
			for _, o := range j.Offices {
				locs = append(locs, o.Location, o.Name)
			}
			posted := parseTime(j.FirstPublished)
			if posted == nil {
				posted = parseTime(j.UpdatedAt)
			}
			jobs = append(jobs, RawJob{
				ExternalID: strconv.FormatInt(j.ID, 10),
				Title:      j.Title,
				Locations:  locs,
				ApplyURL:   j.AbsoluteURL,
				HTML:       decodeDoubleEscapedHTML(j.Content),
				PostedAt:   posted,
				Deadline:   parseTime(j.ApplicationDeadline),
			})
		}
		return jobs, nil
	})
}

func decodeDoubleEscapedHTML(content string) string {
	return html.UnescapeString(content)
}
