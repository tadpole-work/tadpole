package source

import (
	"context"
	"encoding/xml"
	"fmt"
	"strings"
	"time"

	"tadpole.work/tadpole/pkg/fetch"
)

type Teamtailor struct {
	Client  *fetch.Client
	BaseURL string
}

type teamtailorFeed struct {
	Items []struct {
		Title       string `xml:"title"`
		Description string `xml:"description"`
		PubDate     string `xml:"pubDate"`
		Link        string `xml:"link"`
		GUID        string `xml:"guid"`
		Remote      string `xml:"remoteStatus"`
		Locations   []struct {
			Name    string `xml:"name"`
			City    string `xml:"city"`
			Country string `xml:"country"`
		} `xml:"https://teamtailor.com/locations locations>location"`
	} `xml:"channel>item"`
}

func (t Teamtailor) Host() string { return "teamtailor.com" }

func (t Teamtailor) BoardHost(slug string) string {
	if strings.Contains(slug, ".") {
		return slug
	}
	return slug + ".teamtailor.com"
}

func (t Teamtailor) origin(slug string) string {
	if t.BaseURL != "" {
		return t.BaseURL + "/" + slug
	}
	return "https://" + t.BoardHost(slug)
}

var teamtailorRemote = map[string]string{"fully": "remote", "hybrid": "hybrid", "none": "onsite"}

func (t Teamtailor) Fetch(ctx context.Context, slug, etag string) (Result, error) {
	if !validSubdomain(slug) && !validHostname(slug) {
		return Result{Status: StatusError}, fmt.Errorf("teamtailor board %q is neither a subdomain nor a careers hostname", slug)
	}
	return get(ctx, t.Client, t.origin(slug)+"/jobs.rss", etag, func(b []byte) ([]RawJob, error) {
		var feed teamtailorFeed
		if err := xml.Unmarshal(b, &feed); err != nil {
			return nil, err
		}
		jobs := make([]RawJob, 0, len(feed.Items))
		for _, it := range feed.Items {
			var locs []string
			for _, l := range it.Locations {
				name := l.Name
				if name == "" {
					name = joinPlace(l.City, l.Country)
				}
				locs = append(locs, name)
			}
			job := RawJob{
				ExternalID:    it.GUID,
				Title:         strings.TrimSpace(it.Title),
				Locations:     locs,
				WorkplaceHint: teamtailorRemote[it.Remote],
				ApplyURL:      strings.TrimSpace(it.Link),
				HTML:          it.Description,
			}
			if p, err := time.Parse(time.RFC1123Z, it.PubDate); err == nil {
				job.PostedAt = &p
			}
			jobs = append(jobs, job)
		}
		return jobs, nil
	})
}
