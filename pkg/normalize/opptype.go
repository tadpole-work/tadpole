package normalize

import "regexp"

type Classification struct {
	Type       string
	Confidence float32
}

const ConfidentAtOrAbove = 0.8

type rule struct {
	re        *regexp.Regexp
	typ       string
	titleConf float32
	descConf  float32
}

var rulesMostSpecificFirst = []rule{
	{regexp.MustCompile(`(?i)\b(spring (week|insight)|insight (week|programme|program|day))\b`), "spring_week", 1.0, 0.6},
	{regexp.MustCompile(`(?i)\bsummer placement\b`), "placement", 0.7, 0.5},
	{regexp.MustCompile(`(?i)\b(industrial placement|year in industry|sandwich placement|placement( year)?)\b`), "placement", 1.0, 0.6},
	{regexp.MustCompile(`(?i)\bsummer (intern|internship|analyst|associate)s?\b`), "summer_internship", 1.0, 0.6},
	{regexp.MustCompile(`(?i)\b(off-?cycle|(autumn|winter|spring|fall) intern(ship)?)\b`), "off_cycle_internship", 1.0, 0.6},
	{regexp.MustCompile(`(?i)\b(co-?op|work term)\b`), "coop", 1.0, 0.6},
	{regexp.MustCompile(`(?i)\b(degree |higher )?apprentice(ship)?s?\b`), "apprenticeship", 1.0, 0.6},
	{regexp.MustCompile(`(?i)\b(graduate (scheme|programme|program)|grad scheme)\b`), "graduate_scheme", 1.0, 0.6},
	{regexp.MustCompile(`(?i)\b(new grad(uate)?|university grad(uate)?|early careers?)\b`), "graduate_scheme", 0.9, 0.5},
	{regexp.MustCompile(`(?i)\b(graduate|grad)\b[\w\s]{0,25}?\b(analyst|engineer|developer|researcher|designer|trader|quant)`), "graduate_scheme", 0.9, 0.5},
	{regexp.MustCompile(`(?i)(,|-|–)\s*graduate\s*$`), "graduate_scheme", 0.9, 0.5},
	{regexp.MustCompile(`(?i)\bintern(ship)?s?\b`), "summer_internship", 0.8, 0.5},
	{regexp.MustCompile(`(?i)\bcampus\b`), "other_early_careers", 0.7, 0.4},
}

var seniority = regexp.MustCompile(`(?i)\b(senior|sr\.?|lead|principal|staff|manager|head of|director)\b`)

func Classify(title, description string) Classification {
	for _, r := range rulesMostSpecificFirst {
		if r.re.MatchString(title) {
			return Classification{r.typ, r.titleConf}
		}
	}
	if seniority.MatchString(title) {
		return Classification{"not_early_careers", 0.9}
	}
	for _, r := range rulesMostSpecificFirst {
		if r.re.MatchString(description) {
			return Classification{r.typ, r.descConf}
		}
	}
	return Classification{"not_early_careers", 0.5}
}
