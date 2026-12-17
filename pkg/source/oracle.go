package source

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"tadpole.work/tadpole/pkg/fetch"
)

type Oracle struct {
	Client     *fetch.Client
	BaseURL    string
	Wait       func(ctx context.Context, host string) error
	WantDetail func(title, location string) bool
}

const (
	oraclePageSize = 200
	oracleMaxPages = 100
)

var oracleSite = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

type oracleBoard struct{ host, site string }

func parseOracleSlug(slug string) (oracleBoard, error) {
	host, site, ok := strings.Cut(slug, "/")
	if !ok || !validHostname(host) || !oracleSite.MatchString(site) {
		return oracleBoard{}, fmt.Errorf("oracle slug %q is not host/site", slug)
	}
	return oracleBoard{host, site}, nil
}

type oracleRequisition struct {
	ID                 string `json:"Id"`
	Title              string `json:"Title"`
	PostedDate         string `json:"PostedDate"`
	PostingEndDate     string `json:"PostingEndDate"`
	PrimaryLocation    string `json:"PrimaryLocation"`
	PrimaryCountry     string `json:"PrimaryLocationCountry"`
	WorkplaceTypeCode  string `json:"WorkplaceTypeCode"`
	ShortDescription   string `json:"ShortDescriptionStr"`
	SecondaryLocations []struct {
		Name        string `json:"Name"`
		CountryCode string `json:"CountryCode"`
	} `json:"secondaryLocations"`
}

type oracleList struct {
	Items []struct {
		TotalJobsCount  int                 `json:"TotalJobsCount"`
		RequisitionList []oracleRequisition `json:"requisitionList"`
	} `json:"items"`
}

type oracleDetail struct {
	Items []struct {
		Title                   string `json:"Title"`
		ExternalPostedStartDate string `json:"ExternalPostedStartDate"`
		ExternalPostedEndDate   string `json:"ExternalPostedEndDate"`
		ExternalDescription     string `json:"ExternalDescriptionStr"`
		ExternalResponsibility  string `json:"ExternalResponsibilitiesStr"`
		ExternalQualifications  string `json:"ExternalQualificationsStr"`
		CorporateDescription    string `json:"CorporateDescriptionStr"`
		OrganizationDescription string `json:"OrganizationDescriptionStr"`
	} `json:"items"`
}

var oracleWorkplace = map[string]string{"ORA_REMOTE": "remote", "ORA_HYBRID": "hybrid", "ORA_ON_SITE": "onsite"}

func (o Oracle) Host() string { return "oraclecloud.com" }

func (o Oracle) BoardHost(slug string) string {
	b, err := parseOracleSlug(slug)
	if err != nil {
		return o.Host()
	}
	return b.host
}

func (o Oracle) withWait(wait func(ctx context.Context, host string) error) Source {
	o.Wait = wait
	return o
}

func (o Oracle) origin(b oracleBoard) string {
	if o.BaseURL != "" {
		return o.BaseURL
	}
	return "https://" + b.host
}

func (o Oracle) get(ctx context.Context, host, u string) (fetch.Response, error) {
	if err := waitFor(ctx, o.Wait, host); err != nil {
		return fetch.Response{}, err
	}
	return o.Client.Get(ctx, u, "")
}

func (o Oracle) Fetch(ctx context.Context, slug, _ string) (Result, error) {
	b, err := parseOracleSlug(slug)
	if err != nil {
		return Result{Status: StatusError}, err
	}
	api := o.origin(b) + "/hcmRestApi/resources/latest/"
	var pages []json.RawMessage
	var reqs []oracleRequisition
	seen := map[string]bool{}
	for page := 0; page < oracleMaxPages; page++ {
		finder := fmt.Sprintf("findReqs;siteNumber=%s,limit=%d,offset=%d,sortBy=POSTING_DATES_DESC", b.site, oraclePageSize, len(reqs))
		res, err := o.get(ctx, b.host, api+"recruitingCEJobRequisitions?onlyData=true&expand=requisitionList.secondaryLocations&finder="+url.QueryEscape(finder))
		if err != nil {
			return Result{Status: StatusError, HTTPStatus: res.Status}, err
		}
		if res.Status == http.StatusNotFound {
			return notFound(res), nil
		}
		if res.Status != http.StatusOK {
			return unexpected(res)
		}
		p, err := decode[oracleList](res.Body)
		if err != nil {
			return Result{Status: StatusError, HTTPStatus: res.Status}, fmt.Errorf("parse: %w", err)
		}
		pages = append(pages, res.Body)
		if len(p.Items) == 0 {
			break
		}
		added := 0
		for _, r := range p.Items[0].RequisitionList {
			if r.ID != "" && !seen[r.ID] {
				seen[r.ID] = true
				reqs = append(reqs, r)
				added++
			}
		}
		if added == 0 || len(reqs) >= p.Items[0].TotalJobsCount {
			break
		}
	}
	details := map[string]json.RawMessage{}
	jobs := make([]RawJob, 0, len(reqs))
	for _, r := range reqs {
		locs := []string{r.PrimaryLocation}
		for _, l := range r.SecondaryLocations {
			if l.Name != "" && l.Name != r.PrimaryLocation && !strings.HasSuffix(r.PrimaryLocation, l.Name) {
				locs = append(locs, l.Name)
			}
		}
		job := RawJob{
			ExternalID:    r.ID,
			Title:         r.Title,
			Locations:     locs,
			Country:       r.PrimaryCountry,
			WorkplaceHint: oracleWorkplace[r.WorkplaceTypeCode],
			ApplyURL:      "https://" + b.host + "/hcmUI/CandidateExperience/en/sites/" + url.PathEscape(b.site) + "/job/" + url.PathEscape(r.ID),
			PostedAt:      parseLooseTime(r.PostedDate),
			Deadline:      parseLooseTime(r.PostingEndDate),
		}
		if r.ShortDescription != "" {
			job.HTML = "<p>" + html.EscapeString(r.ShortDescription) + "</p>"
		}
		if !workdaySenior.MatchString(r.Title) && (o.WantDetail == nil || o.WantDetail(r.Title, r.PrimaryLocation)) {
			finder := fmt.Sprintf(`ById;Id="%s",siteNumber=%s`, r.ID, b.site)
			res, err := o.get(ctx, b.host, api+"recruitingCEJobRequisitionDetails?expand=all&onlyData=true&finder="+url.QueryEscape(finder))
			if err != nil {
				return Result{Status: StatusError}, err
			}
			if res.Status == http.StatusOK {
				d, err := decode[oracleDetail](res.Body)
				if err != nil {
					return Result{Status: StatusError, HTTPStatus: res.Status}, fmt.Errorf("parse %s: %w", r.ID, err)
				}
				if len(d.Items) > 0 {
					details[r.ID] = res.Body
					applyOracleDetail(&job, d)
				}
			}
		}
		jobs = append(jobs, job)
	}
	raw, err := json.Marshal(map[string]any{"pages": pages, "details": details})
	if err != nil {
		return Result{Status: StatusError}, err
	}
	return Result{Status: StatusOK, HTTPStatus: http.StatusOK, Raw: raw, Jobs: jobs}, nil
}

func applyOracleDetail(job *RawJob, d oracleDetail) {
	i := d.Items[0]
	if i.Title != "" {
		job.Title = i.Title
	}
	var body strings.Builder
	seen := map[string]bool{}
	for _, part := range []struct{ title, text string }{
		{"", i.ExternalDescription},
		{"Responsibilities", i.ExternalResponsibility},
		{"Qualifications", i.ExternalQualifications},
		{"About us", i.CorporateDescription},
	} {
		key := strings.TrimSpace(part.text)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		if part.title != "" {
			fmt.Fprintf(&body, "<h3>%s</h3>", part.title)
		}
		body.WriteString(part.text)
	}
	if body.Len() > 0 {
		job.HTML = body.String()
	}
	if t := parseLooseTime(i.ExternalPostedStartDate); t != nil {
		job.PostedAt = t
	}
	if t := parseLooseTime(i.ExternalPostedEndDate); t != nil {
		job.Deadline = t
	}
}
