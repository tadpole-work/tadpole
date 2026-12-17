package insights

import (
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

const (
	CycleGap     = 180 * 24 * time.Hour
	CensorWindow = 3 * 24 * time.Hour
	Late         = 60 * 24 * time.Hour
	Tolerance    = 14 * 24 * time.Hour
)

const notEarlyCareers = "not_early_careers"

type Posting struct {
	CompanyID       string
	Company         string
	Title           string
	OpportunityType string
	FirstSeen       time.Time
	Open            bool
}

type Opening struct {
	At       time.Time `json:"at"`
	Censored bool      `json:"censored,omitempty"`
}

type Programme struct {
	Key             string    `json:"key"`
	CompanyID       string    `json:"companyId"`
	Company         string    `json:"company"`
	Title           string    `json:"title"`
	OpportunityType string    `json:"opportunityType"`
	Openings        []Opening `json:"openings"`
	Open            bool      `json:"open"`
}

var (
	classOf   = regexp.MustCompile(`\bclass of\s+(19|20)\d{2}\b`)
	yearRange = regexp.MustCompile(`\b(19|20)\d{2}\s*[/\-–—]\s*((19|20)\d{2}|\d{2})\b`)
	fiscal    = regexp.MustCompile(`\bfy\s?\d{2}(\s*[/\-–—]\s*\d{2})?\b`)
	year      = regexp.MustCompile(`\b(19|20)\d{2}\b`)
	shortYear = regexp.MustCompile(`['’]\d{2}\b`)
)

func TitleFamily(title string) string {
	t := strings.ToLower(title)
	for _, re := range []*regexp.Regexp{classOf, yearRange, fiscal, year, shortYear} {
		t = re.ReplaceAllString(t, " ")
	}
	t = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return ' '
	}, t)
	return strings.Join(strings.Fields(t), " ")
}

func ProgrammeKey(companyID, opportunityType, title string) string {
	return companyID + "|" + opportunityType + "|" + TitleFamily(title)
}

func Programmes(postings []Posting, trackedSince map[string]time.Time) []Programme {
	byKey := map[string][]Posting{}
	for _, p := range postings {
		if p.OpportunityType == notEarlyCareers || p.FirstSeen.IsZero() || TitleFamily(p.Title) == "" {
			continue
		}
		k := ProgrammeKey(p.CompanyID, p.OpportunityType, p.Title)
		byKey[k] = append(byKey[k], p)
	}
	out := make([]Programme, 0, len(byKey))
	for k, ps := range byKey {
		slices.SortFunc(ps, func(a, b Posting) int { return a.FirstSeen.Compare(b.FirstSeen) })
		last := ps[len(ps)-1]
		pr := Programme{Key: k, CompanyID: last.CompanyID, Company: last.Company, Title: last.Title, OpportunityType: last.OpportunityType}
		since, tracked := trackedSince[last.CompanyID]
		for _, p := range ps {
			pr.Open = pr.Open || p.Open
			if n := len(pr.Openings); n > 0 && p.FirstSeen.Sub(pr.Openings[n-1].At) <= CycleGap {
				continue
			}
			pr.Openings = append(pr.Openings, Opening{At: p.FirstSeen,
				Censored: tracked && p.FirstSeen.Sub(since) < CensorWindow})
		}
		out = append(out, pr)
	}
	slices.SortFunc(out, func(a, b Programme) int { return strings.Compare(a.Key, b.Key) })
	return out
}

type Prediction struct {
	Programme Programme `json:"programme"`
	At        time.Time `json:"at"`
	Basis     int       `json:"basis"`
}

func Predict(p Programme, now time.Time) (Prediction, bool) {
	if p.Open {
		return Prediction{}, false
	}
	at, basis, ok := next(p.Openings)
	if !ok {
		return Prediction{}, false
	}
	for at.Before(now.Add(-Late)) {
		at = at.AddDate(1, 0, 0)
	}
	return Prediction{Programme: p, At: at, Basis: basis}, true
}

func next(openings []Opening) (time.Time, int, bool) {
	var usable []time.Time
	for _, o := range openings {
		if !o.Censored {
			usable = append(usable, o.At)
		}
	}
	if len(usable) == 0 {
		return time.Time{}, 0, false
	}
	anchor := usable[len(usable)-1]
	offsets := make([]time.Duration, 0, len(usable))
	for _, u := range usable {
		offsets = append(offsets, alignTo(u, anchor).Sub(anchor))
	}
	at := anchor.Add(median(offsets)).AddDate(1, 0, 0)
	latest := openings[len(openings)-1].At
	for at.Sub(latest) <= CycleGap {
		at = at.AddDate(1, 0, 0)
	}
	return at, len(usable), true
}

func alignTo(t, ref time.Time) time.Time {
	for t.Sub(ref) > 183*24*time.Hour {
		t = t.AddDate(-1, 0, 0)
	}
	for ref.Sub(t) > 183*24*time.Hour {
		t = t.AddDate(1, 0, 0)
	}
	return t
}

func median(ds []time.Duration) time.Duration {
	s := slices.Clone(ds)
	slices.Sort(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}
