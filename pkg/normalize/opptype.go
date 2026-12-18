package normalize

import "regexp"

type Classification struct {
	Type       string
	Confidence float32
}

const ConfidentAtOrAbove = 0.8

type rule struct {
	re   *regexp.Regexp
	typ  string
	conf float32
}

var rulesMostSpecificFirst = []rule{
	{regexp.MustCompile(`(?i)\b(spring (week|insight)|insight (week|programme|program|day))\b`), "spring_week", 1.0},
	{regexp.MustCompile(`(?i)\bsummer placement\b`), "placement", 0.7},
	{regexp.MustCompile(`(?i)\b(industrial placement|year in industry|sandwich placement|placement( year)?)\b`), "placement", 1.0},
	{regexp.MustCompile(`(?i)\bsummer (intern|internship|analyst|associate)s?\b`), "summer_internship", 1.0},
	{regexp.MustCompile(`(?i)\b(off-?cycle|(autumn|winter|spring|fall) intern(ship)?)\b`), "off_cycle_internship", 1.0},
	{regexp.MustCompile(`(?i)\b(co-?op|work term)\b`), "coop", 1.0},
	{regexp.MustCompile(`(?i)\b(degree |higher )?apprentice(ship)?s?\b`), "apprenticeship", 1.0},
	{regexp.MustCompile(`(?i)\b(graduate (scheme|programme|program)|grad scheme)\b`), "graduate_scheme", 1.0},
	{regexp.MustCompile(`(?i)\b((new|recent) (college |university )?grad(uate)?s?|(university|college) grad(uate)?s?|ncg|early careers?)\b`), "graduate_scheme", 0.9},
	{regexp.MustCompile(`(?i)\b(grad(uate)?s?( class)?( of)? 20\d\d|20\d\d (new |college |university )?grad(uate)?s?|class of 20\d\d)\b`), "graduate_scheme", 0.9},
	{regexp.MustCompile(`(?i)\b(graduate|grad)\b[\w\s]{0,25}?\b(analyst|engineer|developer|researcher|designer|trader|quant)`), "graduate_scheme", 0.9},
	{regexp.MustCompile(`(?i)(,|-|–)\s*graduate\s*$`), "graduate_scheme", 0.9},
	{regexp.MustCompile(`(?i)\bintern(ship)?s?\b`), "summer_internship", 0.8},
	{regexp.MustCompile(`(?i)\b(20\d\d )?grad(uate)?s\b|\bgraduate opportunit(y|ies)\b`), "graduate_scheme", 0.9},
}

var weakTitleRules = []rule{
	{regexp.MustCompile(`(?i)\bcampus\b`), "other_early_careers", 0.7},
	{regexp.MustCompile(`(?i)\b(fellowship|20(2[5-9]|3\d))\b`), "other_early_careers", 0.7},
}

var descriptionRules = []rule{
	{regexp.MustCompile(`(?i)\b(our|this|the|an?) ([\w-]+ ){0,3}?(spring week|insight (week|programme|program|day))\b`), "spring_week", 0.6},
	{regexp.MustCompile(`(?i)\b(our|this|the|an?) ([\w-]+ ){0,3}?(industrial placement|year in industry|sandwich placement|placement year)\b`), "placement", 0.6},
	{regexp.MustCompile(`(?i)\b(our|this|the|an?) ([\w-]+ ){0,3}?(degree |higher )?apprenticeship\b`), "apprenticeship", 0.6},
	{regexp.MustCompile(`(?i)\b(our|this|the|an?) ([\w-]+ ){0,3}?(graduate|new grad) (scheme|programme|program)\b`), "graduate_scheme", 0.6},
	{regexp.MustCompile(`(?i)\b(during|throughout|over the course of) (the|your|this) internship\b|\b(our|this|the) (summer )?internship (is|will|runs|lasts|program|programme)\b|\bas an? ([\w&-]+ ){1,4}intern,? you`), "summer_internship", 0.5},
}

var recruiting = regexp.MustCompile(`(?i)\brecruit(er|ers|ing|ment)?\b|\bsourc(er|ers|ing)\b|\btalent acquisition\b`)

var earlyCareersStaff = regexp.MustCompile(`(?i)\b((early careers?|campus|emerging talent|internships?)( (programs?|programmes?|relations|recruit\w*|talent|hiring|engagement|outreach))?|(graduate|university|student|intern|apprenticeship) (programs?|programmes?|relations|recruit\w*|talent|hiring|engagement|outreach)) (coordinator|manager|lead|partner|specialist|advisor|adviser|officer|director|administrator)\b|\b(head|director|manager|lead) (of|for) (early careers?|graduates?|campus|university|interns?|internships?|emerging talent|students?|apprenticeships?)\b`)

var seniority = regexp.MustCompile(`(?i)\b(senior|sr\.?|lead|principal|staff|manager|head of|director)\b`)

var (
	postgraduateOnly = regexp.MustCompile(`(?i)\b(ph\.?d'?s?|doctoral|doctorate|post-?docs?|postdoctoral|mba)\b`)
	degreeStudents   = regexp.MustCompile(`(?i)\b(bachelor'?s?|master'?s?|undergraduates?|bsc?|msc?|b\.s|m\.s|ba|meng|beng)\b`)
	schoolPupils     = regexp.MustCompile(`(?i)\b(years? ?(9|1[0-3])|sixth[- ]form(ers?)?|(high|secondary)[- ]school|school (students?|pupils?))\b`)
	schoolPupilsText = regexp.MustCompile(`(?i)\b(years? (9|1[0-3])|sixth[- ]form(ers?)?|(high|secondary)[- ]school (students?|pupils?)|school pupils?|aged? 1[4-7])\b`)
	workExperience   = regexp.MustCompile(`(?i)\bwork experience\b`)
	universityLevel  = regexp.MustCompile(`(?i)\b(intern(ship)?s?|placements?|(under)?graduates?|university|apprentice(ship)?s?)\b`)
)

func outsideUniversity(title string) bool {
	if postgraduateOnly.MatchString(title) && !degreeStudents.MatchString(title) {
		return true
	}
	return schoolPupils.MatchString(title) || workExperience.MatchString(title) && !universityLevel.MatchString(title)
}

func Classify(title, description string) Classification {
	if recruiting.MatchString(title) || earlyCareersStaff.MatchString(title) || outsideUniversity(title) {
		return Classification{"not_early_careers", 0.9}
	}
	if r, ok := firstMatch(rulesMostSpecificFirst, title); ok {
		return Classification{r.typ, r.conf}
	}
	if schoolPupilsText.MatchString(description) {
		return Classification{"not_early_careers", 0.9}
	}
	if seniority.MatchString(title) {
		return Classification{"not_early_careers", 0.9}
	}
	if r, ok := firstMatch(weakTitleRules, title); ok {
		return Classification{r.typ, r.conf}
	}
	if r, ok := firstMatch(descriptionRules, description); ok {
		return Classification{r.typ, r.conf}
	}
	return Classification{"not_early_careers", 0.5}
}

func firstMatch(rules []rule, text string) (rule, bool) {
	for _, r := range rules {
		if r.re.MatchString(text) {
			return r, true
		}
	}
	return rule{}, false
}
