package careers

import (
	"regexp"
	"strconv"
	"time"

	"tadpole.work/tadpole/pkg/normalize"
)

const Version = "4"

const (
	RoleSpringWeek  = "spring_week"
	RoleInsight     = "insight"
	RoleInternship  = "internship"
	RolePlacement   = "placement"
	RoleGradScheme  = "grad_scheme"
	RoleApprentice  = "apprenticeship"
	RoleOther       = "other"
	RoleNotEarly    = "none"
	YearFirst       = "first"
	YearSecond      = "second"
	YearPenultimate = "penultimate"
	YearFinal       = "final"
	YearGraduate    = "graduate"
	SponsorYes      = "yes"
	SponsorNo       = "no"
	SponsorUnknown  = "unknown"
)

var RoleTypes = []string{RoleSpringWeek, RoleInsight, RoleInternship, RolePlacement, RoleGradScheme, RoleApprentice, RoleOther, RoleNotEarly}

var YearGroups = []string{YearFirst, YearSecond, YearPenultimate, YearFinal, YearGraduate}

var Sponsorships = []string{SponsorYes, SponsorNo, SponsorUnknown}

type Posting struct {
	Title           string
	Description     string
	OpportunityType string
	Seen            time.Time
}

type Tags struct {
	RoleType        string
	YearEligibility []string
	OpensAt         *time.Time
	Sponsorship     string
}

func Tag(p Posting) Tags {
	role := roleType(p)
	return Tags{
		RoleType:        role,
		YearEligibility: yearEligibility(p.Title+"\n"+p.Description, role, p.Seen),
		OpensAt:         normalize.ParseOpening(p.Description, p.Seen),
		Sponsorship:     sponsorship(p.Description),
	}
}

var (
	insightEvent = regexp.MustCompile(`(?i)\b(insight (day|event|evening|session)s?|open days?|discovery days?|taster days?)\b`)
	springWeek   = regexp.MustCompile(`(?i)\b(spring (week|insight|programme|program)|insight (week|programme|program))\b`)
)

var roleByOpportunity = map[string]string{
	"summer_internship":    RoleInternship,
	"off_cycle_internship": RoleInternship,
	"coop":                 RoleInternship,
	"placement":            RolePlacement,
	"graduate_scheme":      RoleGradScheme,
	"apprenticeship":       RoleApprentice,
	"other_early_careers":  RoleOther,
	"not_early_careers":    RoleNotEarly,
}

func roleType(p Posting) string {
	if p.OpportunityType == "not_early_careers" {
		return RoleNotEarly
	}
	if springWeek.MatchString(p.Title) {
		return RoleSpringWeek
	}
	if insightEvent.MatchString(p.Title) {
		return RoleInsight
	}
	if p.OpportunityType == "spring_week" {
		if insightEvent.MatchString(p.Description) && !springWeek.MatchString(p.Description) {
			return RoleInsight
		}
		return RoleSpringWeek
	}
	if role, ok := roleByOpportunity[p.OpportunityType]; ok {
		return role
	}
	return RoleOther
}

var yearMentions = []struct {
	re   *regexp.Regexp
	year string
}{
	{regexp.MustCompile(`(?i)\b(first|1st)[- ]years?\b`), YearFirst},
	{regexp.MustCompile(`(?i)\byear (1|one) (students?|undergrad)`), YearFirst},
	{regexp.MustCompile(`(?i)\b(second|2nd)[- ]years?\b`), YearSecond},
	{regexp.MustCompile(`(?i)\byear (2|two) (students?|undergrad)`), YearSecond},
	{regexp.MustCompile(`(?i)\bpenultimate[- ]years?\b`), YearPenultimate},
	{regexp.MustCompile(`(?i)\bfinal[- ]years?\b`), YearFinal},
	{regexp.MustCompile(`(?i)\b(recent(ly)? graduat\w*|already graduated|have graduated|graduated (in|within))\b`), YearGraduate},
}

var graduationYear = regexp.MustCompile(`(?i)\b(?:graduat(?:e|es|ing|ion)|grads?|class of)\b[^.\n]{0,40}?\b(20\d\d)\b|\b(20\d\d) (?:(?:new|college|university) )*grad(?:uate)?s?\b`)

var defaultYears = map[string][]string{
	RoleSpringWeek: {YearFirst},
	RoleInsight:    {YearFirst, YearSecond},
	RoleInternship: {YearPenultimate},
	RolePlacement:  {YearSecond, YearPenultimate},
	RoleGradScheme: {YearFinal, YearGraduate},
}

func yearEligibility(text, role string, seen time.Time) []string {
	found := map[string]bool{}
	for _, m := range yearMentions {
		if m.re.MatchString(text) {
			found[m.year] = true
		}
	}
	for _, m := range graduationYear.FindAllStringSubmatch(text, 5) {
		year, _ := strconv.Atoi(m[1] + m[2])
		for _, y := range yearsGraduatingIn(year, seen) {
			found[y] = true
		}
	}
	if len(found) == 0 {
		return append([]string{}, defaultYears[role]...)
	}
	out := make([]string, 0, len(found))
	for _, y := range YearGroups {
		if found[y] {
			out = append(out, y)
		}
	}
	return out
}

func yearsGraduatingIn(year int, seen time.Time) []string {
	academicYearEnds := seen.Year()
	if seen.Month() >= time.September {
		academicYearEnds++
	}
	switch year - academicYearEnds {
	case 0:
		return []string{YearFinal}
	case 1:
		return []string{YearPenultimate}
	case 2:
		return []string{YearFirst, YearSecond}
	case 3:
		return []string{YearFirst}
	}
	if year < academicYearEnds {
		return []string{YearGraduate}
	}
	return nil
}

var (
	noSponsorship = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\b(unable|not able|cannot|can ?not|can't|do not|don't|does not|doesn't|will not|won't|are not able|is not able|not in a position)\b[^.\n]{0,40}\bsponsor`),
		regexp.MustCompile(`(?i)\bsponsorship (is |will )?(not|n't) (be )?(available|offered|provided|possible)`),
		regexp.MustCompile(`(?i)\bwithout (the )?(need for|requiring|requirement for) (visa |work |employer )?sponsorship`),
		regexp.MustCompile(`(?i)\bno (visa |work )?sponsorship\b`),
	}
	yesSponsorship = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\b(visa |work )?sponsorship (is |will be |can be )?(available|offered|provided)`),
		regexp.MustCompile(`(?i)\b(we|will|can|able to|happy to)( offer| provide)? (to )?sponsor\b`),
		regexp.MustCompile(`(?i)\bsponsor(ship of)? (your |a |the )?(skilled worker |work |tier 2 |graduate )?visas?\b`),
	}
)

func sponsorship(description string) string {
	for _, re := range noSponsorship {
		if re.MatchString(description) {
			return SponsorNo
		}
	}
	for _, re := range yesSponsorship {
		if re.MatchString(description) {
			return SponsorYes
		}
	}
	return SponsorUnknown
}
