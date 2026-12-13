package source

import (
	"context"
	"net/url"

	"tadpole.work/tadpole/internal/fetch"
)

type Ashby struct {
	Client  *fetch.Client
	BaseURL string
}

type ashbyBoard struct {
	Jobs []struct {
		ID                 string `json:"id"`
		Title              string `json:"title"`
		Location           string `json:"location"`
		SecondaryLocations []struct {
			Location string `json:"location"`
		} `json:"secondaryLocations"`
		Address struct {
			PostalAddress struct {
				Country string `json:"addressCountry"`
			} `json:"postalAddress"`
		} `json:"address"`
		IsListed        bool   `json:"isListed"`
		IsRemote        bool   `json:"isRemote"`
		WorkplaceType   string `json:"workplaceType"`
		PublishedAt     string `json:"publishedAt"`
		JobURL          string `json:"jobUrl"`
		DescriptionHTML string `json:"descriptionHtml"`
		Compensation    struct {
			Summary string `json:"scrapeableCompensationSalarySummary"`
		} `json:"compensation"`
	} `json:"jobs"`
}

func (a Ashby) Host() string { return hostOf(a.BaseURL) }

func (a Ashby) Fetch(ctx context.Context, slug, etag string) (Result, error) {
	u := a.BaseURL + "/posting-api/job-board/" + url.PathEscape(slug) + "?includeCompensation=true"
	return get(ctx, a.Client, u, etag, func(b []byte) ([]RawJob, error) {
		board, err := decode[ashbyBoard](b)
		if err != nil {
			return nil, err
		}
		jobs := make([]RawJob, 0, len(board.Jobs))
		for _, j := range board.Jobs {
			if !j.IsListed {
				continue
			}
			locs := []string{j.Location}
			if c := j.Address.PostalAddress.Country; c != "" {
				locs[0] = j.Location + ", " + c
			}
			for _, s := range j.SecondaryLocations {
				locs = append(locs, s.Location)
			}
			hint := j.WorkplaceType
			if hint == "" && j.IsRemote {
				hint = "remote"
			}
			jobs = append(jobs, RawJob{
				ExternalID:    j.ID,
				Title:         j.Title,
				Locations:     locs,
				WorkplaceHint: hint,
				ApplyURL:      j.JobURL,
				HTML:          j.DescriptionHTML,
				PostedAt:      parseTime(j.PublishedAt),
				SalaryText:    j.Compensation.Summary,
			})
		}
		return jobs, nil
	})
}
