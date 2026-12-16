package normalize

import (
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	"tadpole.work/tadpole/pkg/source"
)

type Job struct {
	ExternalID         string
	Title              string
	DescriptionMD      string
	ApplyURL           string
	PlaceIDs           []string
	LocationsRaw       []string
	CountryCodes       []string
	WorkMode           string
	RuleType           string
	RuleTypeConfidence float32
	Seniority          string
	Salary             *Salary
	PostedAt           *time.Time
	ClosesAt           *time.Time
	Rolling            bool
	DedupKey           string
	ContentHash        string
	SimHash            int64
}

var ErrInvalid = errors.New("invalid posting")

func Normalize(companyID string, raw source.RawJob, now time.Time) (Job, error) {
	title := strings.Join(strings.Fields(raw.Title), " ")
	if raw.ExternalID == "" || title == "" {
		return Job{}, errors.Join(ErrInvalid, errors.New("missing id or title"))
	}
	if u, err := url.Parse(raw.ApplyURL); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return Job{}, errors.Join(ErrInvalid, errors.New("apply url is not http(s)"))
	}
	md, err := HTMLToMarkdown(raw.HTML)
	if err != nil {
		return Job{}, errors.Join(ErrInvalid, err)
	}

	locsRaw := compact(raw.Locations)
	loc := ParseLocations(locsRaw)
	if cc := raw.Country; len(cc) == 2 && !slices.Contains(loc.Countries, cc) {
		loc.Countries = append(loc.Countries, cc)
		slices.Sort(loc.Countries)
	}
	cls := Classify(title, md)

	ref := now
	if raw.PostedAt != nil {
		ref = *raw.PostedAt
	}
	closes, rolling := ParseDeadline(md, ref)
	if raw.Deadline != nil {
		closes = raw.Deadline
	}

	return Job{
		ExternalID:         raw.ExternalID,
		Title:              title,
		DescriptionMD:      md,
		ApplyURL:           raw.ApplyURL,
		PlaceIDs:           loc.PlaceIDs,
		LocationsRaw:       locsRaw,
		CountryCodes:       loc.Countries,
		WorkMode:           WorkMode(raw.WorkplaceHint, loc),
		RuleType:           cls.Type,
		RuleTypeConfidence: cls.Confidence,
		Seniority:          Seniority(title),
		Salary:             ParseSalary(raw.SalaryText, md, loc.Countries),
		PostedAt:           raw.PostedAt,
		ClosesAt:           closes,
		Rolling:            rolling,
		DedupKey:           DedupKey(companyID, title, locsRaw),
		ContentHash:        ContentHash(title + "\n" + md),
		SimHash:            SimHash(md),
	}, nil
}

func compact(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
