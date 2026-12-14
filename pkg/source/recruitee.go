package source

import (
	"context"
	"fmt"
	"time"

	"tadpole.work/tadpole/pkg/fetch"
)

type Recruitee struct {
	Client  *fetch.Client
	BaseURL string
}

type recruiteeBoard struct {
	Offers []struct {
		ID           int64  `json:"id"`
		Title        string `json:"title"`
		Description  string `json:"description"`
		Requirements string `json:"requirements"`
		CareersURL   string `json:"careers_url"`
		PublishedAt  string `json:"published_at"`
		CloseAt      string `json:"close_at"`
		Location     string `json:"location"`
		Remote       bool   `json:"remote"`
		Hybrid       bool   `json:"hybrid"`
		OnSite       bool   `json:"on_site"`
		Locations    []struct {
			City    string `json:"city"`
			State   string `json:"state"`
			Country string `json:"country"`
		} `json:"locations"`
		Salary struct {
			Min      *string `json:"min"`
			Max      *string `json:"max"`
			Currency *string `json:"currency"`
			Period   *string `json:"period"`
		} `json:"salary"`
	} `json:"offers"`
}

func (r Recruitee) Host() string { return "recruitee.com" }

func (r Recruitee) BoardHost(slug string) string { return slug + ".recruitee.com" }

func (r Recruitee) origin(slug string) string {
	if r.BaseURL != "" {
		return r.BaseURL + "/" + slug
	}
	return "https://" + slug + ".recruitee.com"
}

func (r Recruitee) Fetch(ctx context.Context, slug, etag string) (Result, error) {
	if !validSubdomain(slug) {
		return Result{Status: StatusError}, fmt.Errorf("recruitee slug %q is not a subdomain", slug)
	}
	return get(ctx, r.Client, r.origin(slug)+"/api/offers/", etag, func(b []byte) ([]RawJob, error) {
		board, err := decode[recruiteeBoard](b)
		if err != nil {
			return nil, err
		}
		jobs := make([]RawJob, 0, len(board.Offers))
		for _, o := range board.Offers {
			var locs []string
			for _, l := range o.Locations {
				locs = append(locs, joinPlace(l.City, l.State, l.Country))
			}
			if len(locs) == 0 && o.Location != "" {
				locs = []string{o.Location}
			}
			hint := ""
			switch {
			case o.Remote:
				hint = "remote"
			case o.Hybrid:
				hint = "hybrid"
			case o.OnSite:
				hint = "onsite"
			}
			jobs = append(jobs, RawJob{
				ExternalID:    fmt.Sprint(o.ID),
				Title:         o.Title,
				Locations:     locs,
				WorkplaceHint: hint,
				ApplyURL:      o.CareersURL,
				HTML:          o.Description + o.Requirements,
				PostedAt:      recruiteeTime(o.PublishedAt),
				Deadline:      recruiteeTime(o.CloseAt),
				SalaryText:    recruiteeSalary(o.Salary.Min, o.Salary.Max, o.Salary.Currency, o.Salary.Period),
			})
		}
		return jobs, nil
	})
}

func recruiteeTime(s string) *time.Time {
	t, err := time.Parse("2006-01-02 15:04:05 MST", s)
	if err != nil {
		return parseTime(s)
	}
	return &t
}

var recruiteeSymbols = map[string]string{"GBP": "£", "USD": "$"}

func recruiteeSalary(lo, hi, currency, period *string) string {
	if lo == nil || currency == nil {
		return ""
	}
	symbol, ok := recruiteeSymbols[*currency]
	if !ok {
		return ""
	}
	out := symbol + *lo
	if hi != nil && *hi != *lo {
		out += " - " + symbol + *hi
	}
	if period != nil {
		out += " per " + *period
	}
	return out
}
