package tags

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const Version = "1"

const (
	LevelIntern      = "intern"
	LevelEntry       = "entry"
	LevelMid         = "mid"
	LevelSenior      = "senior"
	LevelLead        = "lead"
	LevelExecutive   = "executive"
	LevelUnspecified = "unspecified"
)

var Levels = []string{LevelIntern, LevelEntry, LevelMid, LevelSenior, LevelLead, LevelExecutive, LevelUnspecified}

var Functions = []string{"engineering", "data", "design", "product", "marketing", "sales", "finance", "operations", "legal", "people", "research", "other"}

var EmploymentTypes = []string{"full_time", "part_time", "contract", "internship", "temporary"}

var Workplaces = []string{"onsite", "hybrid", "remote", "unknown"}

type Posting struct {
	Title        string
	Description  string
	LocationsRaw []string
	CountryCodes []string
	WorkMode     string
}

type Tags struct {
	Level          string
	Function       string
	EmploymentType string
	Workplace      string
	RemoteRegions  []string
}

func Tag(p Posting) Tags {
	level := Level(p.Title, p.Description)
	workplace := Workplace(p.WorkMode, p.Title+"\n"+strings.Join(p.LocationsRaw, "\n"), p.Description)
	t := Tags{
		Level:          level,
		Function:       Function(p.Title),
		EmploymentType: EmploymentType(p.Title, p.Description, level),
		Workplace:      workplace,
		RemoteRegions:  []string{},
	}
	if workplace == "remote" {
		t.RemoteRegions = RemoteRegions(p.LocationsRaw, p.CountryCodes)
	}
	return t
}

type rule struct {
	re    *regexp.Regexp
	value string
}

func first(rules []rule, text string) string {
	for _, r := range rules {
		if r.re.MatchString(text) {
			return r.value
		}
	}
	return ""
}

var levelRulesMostSpecificFirst = []rule{
	{regexp.MustCompile(`(?i)\b(intern(ship)?s?|placements?|spring (week|insight)|insight (week|programme|program|day)|co-?op|work term|apprentice(ship)?s?|praktikant(in)?|praktikum|werkstudent(in)?|stagiaire|alternant(e)?|becari[oa]|pr[áa]cticas|pasant[íi]a)\b`), LevelIntern},
	{regexp.MustCompile(`(?i)\b(chief \w+ officer|c[etfomp]o|vice president|s?vp|evp|managing director|director|directeur|directrice|direktor(in)?|gesch[äa]ftsf[üu]hrer(in)?|directora)\b`), LevelExecutive},
	{regexp.MustCompile(`(?i)\b(head of|principal|staff|lead|(engineering|team|people|development) manager|leiter(in)?|teamleiter(in)?|responsable|chef de|jefe de|jefa de)\b`), LevelLead},
	{regexp.MustCompile(`(?i)(\b(senior|sr\.?|confirm[ée]e?|s[ée]nior)(\b|\s)|\b(iii|iv|3|4)\s*$)`), LevelSenior},
	{regexp.MustCompile(`(?i)(\b(mid[- ]level|intermediate)\b|\b(ii|2)\s*$)`), LevelMid},
	{regexp.MustCompile(`(?i)\b(graduate|grad|new grad|junior|jr\.?|entry[- ]level|trainee|early careers?|berufseinsteiger(in)?|d[ée]butant(e)?|absolvent(in)?)\b`), LevelEntry},
}

var yearsOfExperience = regexp.MustCompile(`(?i)\b(\d{1,2})\s*(?:\+|-\s*\d{1,2}|to \d{1,2})?\s*(?:years?|yrs?|jahre|ans|años)\b[^.\n]{0,40}?(experience|erfahrung|exp[ée]rience|experiencia)`)

func Level(title, description string) string {
	if l := first(levelRulesMostSpecificFirst, title); l != "" {
		return l
	}
	m := yearsOfExperience.FindStringSubmatch(description)
	if m == nil {
		return LevelUnspecified
	}
	years, _ := strconv.Atoi(m[1])
	switch {
	case years <= 1:
		return LevelEntry
	case years <= 4:
		return LevelMid
	case years <= 9:
		return LevelSenior
	}
	return LevelLead
}

var functionRulesMostSpecificFirst = []rule{
	{regexp.MustCompile(`(?i)\b(legal|counsel|lawyer|solicitor|paralegal|attorney|compliance|privacy officer)\b`), "legal"},
	{regexp.MustCompile(`(?i)\b(sales engineer|solutions? (engineer|consultant|architect)|pre-?sales|account (executive|manager|director)|key accounts?|accounts manager|business development|bdr|sdr|sales|vertrieb|commercial)\b`), "sales"},
	{regexp.MustCompile(`(?i)\b(customer success|customer experience|customer service|customer support)\b`), "operations"},
	{regexp.MustCompile(`(?i)\b(product (manager|owner|lead|director|management)|head of product|vp product|chief product officer)\b`), "product"},
	{regexp.MustCompile(`(?i)\b(product marketing|marketing|growth|seo|content|brand|communications|pr|social media)\b`), "marketing"},
	{regexp.MustCompile(`(?i)\b(designer|illustrator|ux research(er)?|user research(er)?|head of design|design (lead|director|manager)|product design|graphic design)\b`), "design"},
	{regexp.MustCompile(`(?i)\b(data (scien\w*|engineer\w*|analy\w*)|analytics|machine learning|ml|ai engineer|bi (analyst|developer|engineer)|business intelligence|statistician)\b`), "data"},
	{regexp.MustCompile(`(?i)\b(research scientist|researcher|research (associate|fellow|intern))\b`), "research"},
	{regexp.MustCompile(`(?i)\b(recruit\w*|talent|human resources|hr|people (partner|operations|team)|people)\b`), "people"},
	{regexp.MustCompile(`(?i)\b(engineer\w*|developer|software|sre|devops|backend|back-end|frontend|front-end|full[- ]?stack|programmer|architect|tech(nical)? lead|infrastructure|platform|security|qa|tester|ingenieur(in)?|\w*entwickler(in)?|d[ée]veloppeur(se)?|ing[ée]nieur(e)?|desarrollador(a)?|ingenier[oa])\b`), "engineering"},
	{regexp.MustCompile(`(?i)\b(ux|ui|user research)\b`), "design"},
	{regexp.MustCompile(`(?i)\b(financ\w*|risk|accountant|accounting|fp&a|treasury|tax|audit\w*|controller|payroll|investment|banking|actuar\w*|quant\w*|trader|trading)\b`), "finance"},
	{regexp.MustCompile(`(?i)\b(operations|ops|support|logistics|supply chain|procurement|facilities|program(me)? manager|project manager|office manager|representative|receptionist|administrat\w*|assistant|coordinator)\b`), "operations"},
}

func Function(title string) string {
	if f := first(functionRulesMostSpecificFirst, title); f != "" {
		return f
	}
	return "other"
}

var employmentRulesMostSpecificFirst = []rule{
	{regexp.MustCompile(`(?i)\b(part[- ]time|teilzeit|temps partiel|media jornada|jornada parcial)\b`), "part_time"},
	{regexp.MustCompile(`(?i)\b(contract(or)?|freelance(r)?|fixed[- ]term|befristet|cdd|interim)\b`), "contract"},
	{regexp.MustCompile(`(?i)\b(temporary|temp|seasonal|maternity cover|parental leave cover|aushilfe)\b`), "temporary"},
}

var employmentInDescription = []rule{
	{regexp.MustCompile(`(?i)\b(this is a|this|a|is a) part[- ]time (role|position|job|contract)\b`), "part_time"},
	{regexp.MustCompile(`(?i)\b(this is a|is a|on a) (\d+[- ]month )?(fixed[- ]term|contract) (role|position|contract|basis)\b`), "contract"},
	{regexp.MustCompile(`(?i)\b(this is a|is a) temporary (role|position|contract)\b`), "temporary"},
}

func EmploymentType(title, description, level string) string {
	if t := first(employmentRulesMostSpecificFirst, title); t != "" {
		return t
	}
	if level == LevelIntern {
		return "internship"
	}
	if t := first(employmentInDescription, description); t != "" {
		return t
	}
	return "full_time"
}

var (
	remoteWords = regexp.MustCompile(`(?i)\b(remote|fully remote|work from home|wfh|home[- ]?office|mobiles arbeiten|t[ée]l[ée]travail( complet| total)?|teletrabajo|en remoto|100% remoto|remoto)\b`)
	hybridWords = regexp.MustCompile(`(?i)\b(hybrid|hybride|h[íi]brido|\d days? (a|per) week in (the )?office|\d days? in (the )?office|in (the )?office \d days? (a|per) week)\b`)
	remoteRole  = regexp.MustCompile(`(?i)\b(fully remote|100% remote|remote[- ]first role|(this|the) (role|position|job) is (fully )?remote|you can work from anywhere)\b`)
	notRemote   = regexp.MustCompile(`(?i)\b(not (a )?remote|no remote|non-remote|kein homeoffice|pas de t[ée]l[ée]travail)\b`)
)

func Workplace(fromATS, titleAndLocations, description string) string {
	if fromATS != "" && fromATS != "unknown" {
		return fromATS
	}
	switch {
	case hybridWords.MatchString(titleAndLocations):
		return "hybrid"
	case notRemote.MatchString(titleAndLocations + "\n" + description):
		return "onsite"
	case remoteWords.MatchString(titleAndLocations), remoteRole.MatchString(description):
		return "remote"
	case hybridWords.MatchString(description):
		return "hybrid"
	}
	return "unknown"
}

var regionRules = []rule{
	{regexp.MustCompile(`(?i)\b(anywhere|worldwide|global(ly)?|any location|weltweit|partout)\b`), "worldwide"},
	{regexp.MustCompile(`(?i)\bemea\b`), "emea"},
	{regexp.MustCompile(`(?i)\b(europe|european union|eu|europa)\b`), "europe"},
	{regexp.MustCompile(`(?i)\b(north america|us ?/ ?canada|usa? or canada)\b`), "north_america"},
	{regexp.MustCompile(`(?i)\b(americas|latam|latin america|south america)\b`), "americas"},
	{regexp.MustCompile(`(?i)\b(apac|asia[- ]pacific)\b`), "apac"},
}

func RemoteRegions(locations, countries []string) []string {
	found := map[string]bool{}
	for _, loc := range locations {
		for _, r := range regionRules {
			if r.re.MatchString(loc) {
				found[r.value] = true
			}
		}
	}
	for _, c := range countries {
		found[strings.ToUpper(c)] = true
	}
	out := make([]string, 0, len(found))
	for k := range found {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
