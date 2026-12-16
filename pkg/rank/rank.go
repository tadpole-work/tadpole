package rank

import (
	"cmp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"tadpole.work/tadpole/pkg/careers"
	"tadpole.work/tadpole/pkg/notify"
	"tadpole.work/tadpole/pkg/store"
)

const (
	PathStudent = "student"
	PathGeneral = "general"
)

type Profile struct {
	Path             string             `json:"path,omitempty"`
	YearGroup        string             `json:"yearGroup,omitempty"`
	RoleTypes        []string           `json:"roleTypes,omitempty"`
	Keywords         []string           `json:"keywords,omitempty"`
	Locations        []string           `json:"locations,omitempty"`
	NeedsSponsorship bool               `json:"needsSponsorship,omitempty"`
	Functions        []string           `json:"functions,omitempty"`
	Levels           []string           `json:"levels,omitempty"`
	Countries        []string           `json:"countries,omitempty"`
	Remote           bool               `json:"remote,omitempty"`
	RemoteRegions    []string           `json:"remoteRegions,omitempty"`
	MinSalaryMinor   int64              `json:"minSalaryMinor,omitempty"`
	SalaryCurrency   string             `json:"salaryCurrency,omitempty"`
	BlockedCompanies []string           `json:"blockedCompanies,omitempty"`
	InterestMatch    map[string]float64 `json:"-"`
	TasteMatch       map[string]float64 `json:"-"`
}

type Feedback struct {
	JobID     string
	CompanyID string
	Title     string
	Action    notify.Action
}

type Scored struct {
	Job      store.JobSummary
	Score    float64
	Reasons  []string
	Also     []string
	Features map[string]float64
}

type Ranker interface {
	Rank(p Profile, history []Feedback, jobs []store.JobSummary, now time.Time) []Scored
}

const (
	FeatureKeywordInTitle   = "keyword_title"
	FeatureKeywordInSnippet = "keyword_snippet"
	FeatureInterest         = "interest"
	FeatureTaste            = "taste"
	FeatureTopRole          = "top_role"
	FeatureLocation         = "location"
	FeatureClosingSoon      = "closing_soon"
	FeatureFresh            = "fresh"
	FeatureLikedCompany     = "liked_company"
	FeatureDislikedCompany  = "disliked_company"
	FeatureLikedTitle       = "liked_title"
	FeatureDislikedTitle    = "disliked_title"
)

var Weights = map[string]float64{
	FeatureKeywordInTitle:   2.0,
	FeatureKeywordInSnippet: 0.5,
	FeatureInterest:         3.0,
	FeatureTaste:            2.0,
	FeatureTopRole:          1.5,
	FeatureLocation:         1.0,
	FeatureClosingSoon:      1.0,
	FeatureFresh:            2.0,
	FeatureLikedCompany:     0.5,
	FeatureDislikedCompany:  -0.75,
	FeatureLikedTitle:       1.0,
	FeatureDislikedTitle:    -2.0,
}

const (
	strongInterest    = 0.8
	strongTaste       = 0.9
	similarTitleRatio = 0.5
	closingSoonWindow = 7 * 24 * time.Hour
	newWindow         = 48 * time.Hour
	freshHorizon      = 14 * 24 * time.Hour
)

var seniorLevels = []string{"senior", "lead", "executive"}

type Default struct{}

func (Default) Rank(p Profile, history []Feedback, jobs []store.JobSummary, now time.Time) []Scored {
	dismissed := map[string]bool{}
	for _, f := range history {
		if f.Action == notify.ActionNotForMe {
			dismissed[f.JobID] = true
		}
	}
	out := make([]Scored, 0, len(jobs))
	for _, j := range jobs {
		if dismissed[j.ID] || !Eligible(p, j) {
			continue
		}
		out = append(out, score(p, history, j, now))
	}
	slices.SortStableFunc(out, func(a, b Scored) int {
		if c := cmp.Compare(b.Score, a.Score); c != 0 {
			return c
		}
		if c := b.Job.OpenedAt().Compare(a.Job.OpenedAt()); c != 0 {
			return c
		}
		if c := compareDeadlines(a.Job.ClosesAt, b.Job.ClosesAt); c != 0 {
			return c
		}
		return strings.Compare(a.Job.ID, b.Job.ID)
	})
	return out
}

func Eligible(p Profile, j store.JobSummary) bool {
	if slices.Contains(p.BlockedCompanies, j.CompanyID) {
		return false
	}
	if p.NeedsSponsorship && j.Sponsorship == careers.SponsorNo {
		return false
	}
	if !inPlace(p, j) || belowSalary(p, j) {
		return false
	}
	if len(p.Functions) > 0 && !slices.Contains(p.Functions, j.Function) {
		return false
	}
	if p.Path == PathGeneral {
		return len(p.Levels) == 0 || slices.Contains(p.Levels, j.Seniority)
	}
	if j.RoleType == "" || j.RoleType == careers.RoleNotEarly {
		return false
	}
	if slices.Contains(seniorLevels, j.Seniority) {
		return false
	}
	if p.YearGroup != "" && len(j.YearEligibility) > 0 && !slices.Contains(j.YearEligibility, p.YearGroup) {
		return false
	}
	return len(p.RoleTypes) == 0 || slices.Contains(p.RoleTypes, j.RoleType)
}

func inPlace(p Profile, j store.JobSummary) bool {
	if len(p.Countries) == 0 && !p.Remote {
		return true
	}
	if len(j.CountryCodes) == 0 && j.WorkMode != "remote" {
		return p.Path == PathGeneral
	}
	if j.WorkMode != "remote" || !p.Remote {
		return overlaps(p.Countries, j.CountryCodes)
	}
	if len(j.Regions) == 0 || len(p.RemoteRegions) == 0 || slices.Contains(j.Regions, "worldwide") {
		return true
	}
	return overlaps(p.RemoteRegions, j.Regions) || overlaps(p.Countries, j.Regions)
}

func overlaps(a, b []string) bool {
	for _, v := range a {
		if slices.Contains(b, v) {
			return true
		}
	}
	return false
}

func belowSalary(p Profile, j store.JobSummary) bool {
	s := j.Salary
	return p.MinSalaryMinor > 0 && s != nil && s.Period == "year" && s.Currency == p.SalaryCurrency && max(s.MinMinor, s.MaxMinor) < p.MinSalaryMinor
}

func score(p Profile, history []Feedback, j store.JobSummary, now time.Time) Scored {
	s := Scored{Job: j, Features: map[string]float64{}}
	add := func(feature string, value float64, reason string) {
		if value == 0 {
			return
		}
		s.Features[feature] += value
		if reason != "" {
			s.Reasons = append(s.Reasons, reason)
		}
	}
	title, snippet := strings.ToLower(j.Title), strings.ToLower(j.Snippet)
	for _, k := range p.Keywords {
		k = strings.ToLower(strings.TrimSpace(k))
		switch {
		case k == "":
		case containsWord(title, k):
			add(FeatureKeywordInTitle, 1, "title mentions "+k)
		case containsWord(snippet, k):
			add(FeatureKeywordInSnippet, 1, "mentions "+k)
		}
	}
	if m := p.InterestMatch[j.ID]; m >= strongInterest {
		add(FeatureInterest, m, "matches your interests")
	} else {
		add(FeatureInterest, m, "")
	}
	if m, ok := p.TasteMatch[j.ID]; ok {
		reason := ""
		if m >= strongTaste {
			reason = "like roles you saved"
		}
		add(FeatureTaste, 2*m-1, reason)
	}
	if len(p.RoleTypes) > 0 && p.RoleTypes[0] == j.RoleType {
		add(FeatureTopRole, 1, "your top role type")
	}
	if loc, ok := matchLocation(p.Locations, j.Locations); ok {
		add(FeatureLocation, 1, "in "+loc)
	}
	if j.ClosesAt != nil && j.ClosesAt.After(now) && j.ClosesAt.Sub(now) <= closingSoonWindow {
		add(FeatureClosingSoon, 1, "closes soon")
	}
	if age := max(now.Sub(j.OpenedAt()), 0); age < freshHorizon {
		reason := "recent"
		if age <= newWindow {
			reason = "new"
		}
		add(FeatureFresh, 1-float64(age)/float64(freshHorizon), reason)
	}
	applyFeedback(history, j, add)
	for f, v := range s.Features {
		s.Score += Weights[f] * v
	}
	return s
}

func applyFeedback(history []Feedback, j store.JobSummary, add func(string, float64, string)) {
	words := titleWords(j.Title)
	var likedCompany, dislikedCompany, likedTitle, dislikedTitle bool
	for _, f := range history {
		if f.JobID == j.ID {
			continue
		}
		liked := f.Action == notify.ActionSave || f.Action == notify.ActionApplied
		disliked := f.Action == notify.ActionNotForMe
		similar := overlap(words, titleWords(f.Title)) >= similarTitleRatio
		sameCompany := f.CompanyID == j.CompanyID
		dislikedCompany = dislikedCompany || disliked && sameCompany
		likedCompany = likedCompany || liked && sameCompany
		dislikedTitle = dislikedTitle || disliked && similar
		likedTitle = likedTitle || liked && similar
	}
	switch {
	case dislikedCompany:
		add(FeatureDislikedCompany, 1, "")
	case likedCompany:
		add(FeatureLikedCompany, 1, "an employer you liked")
	}
	switch {
	case dislikedTitle:
		add(FeatureDislikedTitle, 1, "")
	case likedTitle:
		add(FeatureLikedTitle, 1, "similar to roles you liked")
	}
}

func matchLocation(wanted, have []string) (string, bool) {
	for _, w := range wanted {
		for _, h := range have {
			if w != "" && strings.Contains(strings.ToLower(h), strings.ToLower(w)) {
				return w, true
			}
		}
	}
	return "", false
}

var stopWords = map[string]bool{"and": true, "the": true, "of": true, "for": true, "in": true, "a": true, "to": true,
	"2026": true, "2027": true, "2028": true, "spring": true, "week": true, "insight": true, "day": true, "programme": true,
	"program": true, "summer": true, "intern": true, "internship": true, "placement": true, "industrial": true,
	"graduate": true, "scheme": true, "analyst": true, "uk": true, "london": true}

func titleWords(title string) map[string]bool {
	words := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(title), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if !stopWords[w] {
			words[w] = true
		}
	}
	return words
}

func overlap(a, b map[string]bool) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	shared := 0
	for w := range a {
		if b[w] {
			shared++
		}
	}
	return float64(shared) / float64(min(len(a), len(b)))
}

func compareDeadlines(a, b *time.Time) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	default:
		return a.Compare(*b)
	}
}

func containsWord(text, word string) bool {
	for i := 0; ; {
		at := strings.Index(text[i:], word)
		if at < 0 {
			return false
		}
		start, end := i+at, i+at+len(word)
		if !wordRune(text[:start], true) && !wordRune(text[end:], false) {
			return true
		}
		i = start + 1
	}
}

func wordRune(s string, last bool) bool {
	if s == "" {
		return false
	}
	r, _ := utf8.DecodeRuneInString(s)
	if last {
		r, _ = utf8.DecodeLastRuneInString(s)
	}
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}
