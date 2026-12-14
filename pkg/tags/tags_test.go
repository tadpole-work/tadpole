package tags

import (
	"slices"
	"testing"
)

func TestLevel(t *testing.T) {
	tests := []struct {
		title, description, want string
	}{
		{"Software Engineering Intern 2027", "", LevelIntern},
		{"Summer Analyst Internship", "", LevelIntern},
		{"Praktikant (m/w/d) Marketing", "", LevelIntern},
		{"Werkstudent Data Analytics", "", LevelIntern},
		{"Stagiaire Développeur Web", "", LevelIntern},
		{"Becario de Finanzas", "", LevelIntern},
		{"Graduate Software Engineer", "", LevelEntry},
		{"Junior Product Designer", "", LevelEntry},
		{"Berufseinsteiger Vertrieb", "", LevelEntry},
		{"Software Engineer II", "", LevelMid},
		{"Mid-level Backend Developer", "", LevelMid},
		{"Senior Backend Engineer, Payments", "", LevelSenior},
		{"Sr. Data Scientist", "", LevelSenior},
		{"Software Engineer III", "", LevelSenior},
		{"Développeur confirmé Java", "", LevelSenior},
		{"Staff Engineer, Infrastructure", "", LevelLead},
		{"Head of Engineering", "", LevelLead},
		{"Engineering Manager, Platform", "", LevelLead},
		{"Teamleiter Kundenservice", "", LevelLead},
		{"Jefe de Ventas", "", LevelLead},
		{"VP of Engineering", "", LevelExecutive},
		{"Chief Technology Officer", "", LevelExecutive},
		{"Directeur Commercial", "", LevelExecutive},
		{"Geschäftsführer", "", LevelExecutive},
		{"Backend Engineer", "You have 3+ years of experience building APIs.", LevelMid},
		{"Backend Engineer", "We want 6-8 years of professional experience.", LevelSenior},
		{"Backend Engineer", "1 year of experience is enough.", LevelEntry},
		{"Backend Engineer", "Mindestens 5 Jahre Berufserfahrung im Backend.", LevelSenior},
		{"Backend Engineer", "Build services with Go.", LevelUnspecified},
		{"Account Manager", "", LevelUnspecified},
		{"Stage Manager", "", LevelUnspecified},
	}
	for _, tt := range tests {
		if got := Level(tt.title, tt.description); got != tt.want {
			t.Errorf("Level(%q, %q) = %q, want %q", tt.title, tt.description, got, tt.want)
		}
	}
}

func TestFunction(t *testing.T) {
	tests := map[string]string{
		"Senior Backend Engineer":                 "engineering",
		"Site Reliability Engineer (SRE)":         "engineering",
		"Softwareentwickler Java":                 "engineering",
		"Data Engineer":                           "data",
		"Machine Learning Engineer":               "data",
		"Product Designer":                        "design",
		"Senior Product Manager, Growth":          "product",
		"Product Marketing Manager":               "marketing",
		"Sales Engineer":                          "sales",
		"Account Executive, Mid-Market":           "sales",
		"Financial Analyst":                       "finance",
		"Quantitative Trader":                     "finance",
		"Legal Counsel, Commercial":               "legal",
		"Technical Recruiter":                     "people",
		"Research Scientist, Alignment":           "research",
		"Customer Support Specialist":             "operations",
		"Supply Chain Coordinator":                "operations",
		"Chef":                                    "other",
		"Software Engineering Intern 2027":        "engineering",
		"Spring Week 2027 - Global Markets":       "other",
		"Mechanical Design Engineer":              "engineering",
		"Senior Software Engineer - Warehouse UX": "engineering",
		"Software Engineer - Trading Operations":  "engineering",
		"Solutions Architect – Public Sector":     "sales",
		"Technical Lead, API":                     "engineering",
		"Principal Architect":                     "engineering",
		"Senior Key Accounts Manager":             "sales",
		"Customer Success Manager – Digital (Marketing & Commerce) Clouds": "operations",
		"UX Researcher": "design",
	}
	for title, want := range tests {
		if got := Function(title); got != want {
			t.Errorf("Function(%q) = %q, want %q", title, got, want)
		}
	}
}

func TestEmploymentType(t *testing.T) {
	tests := []struct {
		title, description, want string
	}{
		{"Backend Engineer", "", "full_time"},
		{"Backend Engineer (Part-time)", "", "part_time"},
		{"Kundenberater (Teilzeit)", "", "part_time"},
		{"Contract Frontend Developer", "", "contract"},
		{"Designer", "This is a 6-month fixed-term contract.", "contract"},
		{"Analyst", "This is a part-time role, 3 days a week.", "part_time"},
		{"Software Engineering Intern", "", "internship"},
		{"Seasonal Warehouse Associate", "", "temporary"},
		{"Engineer", "We support part-time students in our wider community.", "full_time"},
	}
	for _, tt := range tests {
		level := Level(tt.title, tt.description)
		if got := EmploymentType(tt.title, tt.description, level); got != tt.want {
			t.Errorf("EmploymentType(%q, %q) = %q, want %q", tt.title, tt.description, got, tt.want)
		}
	}
}

func TestWorkplace(t *testing.T) {
	tests := []struct {
		ats, titleAndLocations, description, want string
	}{
		{"remote", "Engineer\nLondon", "", "remote"},
		{"onsite", "Engineer\nRemote", "", "onsite"},
		{"unknown", "Engineer\nRemote - UK", "", "remote"},
		{"unknown", "Engineer\nLondon (Hybrid)", "", "hybrid"},
		{"unknown", "Entwickler\nBerlin", "Wir bieten Homeoffice nach Absprache.", "unknown"},
		{"unknown", "Entwickler\nHomeoffice", "", "remote"},
		{"unknown", "Développeur\nParis - Télétravail", "", "remote"},
		{"unknown", "Desarrollador\nMadrid, híbrido", "", "hybrid"},
		{"unknown", "Engineer\nLondon", "This role is fully remote within the UK.", "remote"},
		{"unknown", "Engineer\nLondon", "We are a remote-friendly company with offices in 4 cities.", "unknown"},
		{"unknown", "Engineer\nLondon", "This is not a remote role.", "onsite"},
		{"unknown", "Engineer\nLondon", "You'll be in the office 3 days a week.", "hybrid"},
		{"", "Engineer\nLondon", "", "unknown"},
	}
	for _, tt := range tests {
		if got := Workplace(tt.ats, tt.titleAndLocations, tt.description); got != tt.want {
			t.Errorf("Workplace(%q, %q, %q) = %q, want %q", tt.ats, tt.titleAndLocations, tt.description, got, tt.want)
		}
	}
}

func TestTag(t *testing.T) {
	got := Tag(Posting{Title: "Senior Backend Engineer", LocationsRaw: []string{"Remote (Europe)"}, CountryCodes: []string{"de"}, WorkMode: "unknown"})
	want := Tags{Level: LevelSenior, Function: "engineering", EmploymentType: "full_time", Workplace: "remote", RemoteRegions: []string{"DE", "europe"}}
	if got.Level != want.Level || got.Function != want.Function || got.EmploymentType != want.EmploymentType ||
		got.Workplace != want.Workplace || !slices.Equal(got.RemoteRegions, want.RemoteRegions) {
		t.Fatalf("Tag = %+v, want %+v", got, want)
	}
	onsite := Tag(Posting{Title: "Engineer", LocationsRaw: []string{"London"}, CountryCodes: []string{"GB"}, WorkMode: "onsite"})
	if onsite.RemoteRegions == nil || len(onsite.RemoteRegions) != 0 {
		t.Fatalf("onsite RemoteRegions = %#v, want empty non-nil", onsite.RemoteRegions)
	}
}

func TestRemoteRegions(t *testing.T) {
	tests := []struct {
		locations, countries, want []string
	}{
		{[]string{"Remote"}, nil, []string{}},
		{[]string{"Remote - Anywhere"}, nil, []string{"worldwide"}},
		{[]string{"Remote, EMEA"}, nil, []string{"emea"}},
		{[]string{"Remote (US or Canada)"}, []string{"US", "CA"}, []string{"CA", "US", "north_america"}},
		{[]string{"Remote APAC"}, nil, []string{"apac"}},
	}
	for _, tt := range tests {
		if got := RemoteRegions(tt.locations, tt.countries); !slices.Equal(got, tt.want) {
			t.Errorf("RemoteRegions(%v, %v) = %v, want %v", tt.locations, tt.countries, got, tt.want)
		}
	}
}
