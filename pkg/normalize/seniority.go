package normalize

import "regexp"

type seniorityRule struct {
	re    *regexp.Regexp
	level string
}

var seniorityRulesMostSpecificFirst = []seniorityRule{
	{regexp.MustCompile(`(?i)\b(intern(ship)?s?|placements?|spring (week|insight)|insight (week|programme|program|day)|co-?op|work term|apprentice(ship)?s?)\b`), "intern"},
	{regexp.MustCompile(`(?i)\b(head of|director|vice president|vp|principal|staff|lead|manager)\b`), "lead"},
	{regexp.MustCompile(`(?i)\b(senior|sr\.?)\b`), "senior"},
	{regexp.MustCompile(`(?i)\b(graduate|grad|new grad|junior|jr\.?|entry[- ]level|trainee|early careers?)\b`), "entry"},
}

func Seniority(title string) string {
	for _, r := range seniorityRulesMostSpecificFirst {
		if r.re.MatchString(title) {
			return r.level
		}
	}
	return "unspecified"
}
