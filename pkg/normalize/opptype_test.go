package normalize

import "testing"

func TestClassify(t *testing.T) {
	cases := []struct {
		title, desc string
		want        string
		wantLLM     bool
	}{
		{"Spring Insight Week 2026", "", "spring_week", false},
		{"Software Engineering Industrial Placement", "", "placement", false},
		{"Summer Placement - Data", "", "placement", true},
		{"Summer Analyst, Markets", "", "summer_internship", false},
		{"Off-cycle Quant Intern", "", "off_cycle_internship", false},
		{"Software Developer Co-op (Fall 2026)", "", "coop", false},
		{"Degree Apprenticeship - Engineering", "", "apprenticeship", false},
		{"Technology Graduate Programme", "", "graduate_scheme", false},
		{"Software Engineer, New Grad", "", "graduate_scheme", false},
		{"Software Engineering Intern", "", "summer_internship", false},
		{"Graduate Product Designer 2027 (London)", "", "graduate_scheme", false},
		{"Graduate Quant Developer", "summer internship mentions", "graduate_scheme", false},
		{"Quantitative Developer/Researcher, Graduate", "", "graduate_scheme", false},
		{"Campus Crypto Researcher (Full-Time)", "", "other_early_careers", true},
		{"Campus Quantitative Trader (Intern)", "", "summer_internship", false},
		{"Senior Backend Engineer", "mentor our interns", "not_early_careers", false},
		{"Analyst", "This is a 12 month industrial placement", "placement", true},
		{"Backend Engineer", "", "not_early_careers", true},
	}
	for _, c := range cases {
		got := Classify(c.title, c.desc)
		if got.Type != c.want {
			t.Errorf("%q: type = %s, want %s", c.title, got.Type, c.want)
		}
		if (got.Confidence < ConfidentAtOrAbove) != c.wantLLM {
			t.Errorf("%q: confidence %.1f, wantLLM=%v", c.title, got.Confidence, c.wantLLM)
		}
	}
}
