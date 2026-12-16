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
		{"PCB Design Engineer - New College Grad 2027", "", "graduate_scheme", false},
		{"ASIC Engineer, NCG", "", "graduate_scheme", false},
		{"Software Engineer (Grad 2027)", "", "graduate_scheme", false},
		{"2027 University Graduate - Hardware", "", "graduate_scheme", false},
		{"Early Careers Program Manager", "", "not_early_careers", false},
		{"Head of Early Careers", "", "not_early_careers", false},
		{"University Relations Specialist", "", "not_early_careers", false},
		{"Internship Programme Coordinator", "", "not_early_careers", false},
		{"Data Center Electrical Engineer", "Experience with campus, data center, colocation, or PoP architecture", "not_early_careers", true},
		{"Corporate Network Engineer", "Design and deploy scalable campus networks. Previous internship experience is a plus.", "not_early_careers", true},
		{"Quantitative Researcher", "Graduate degree in a quantitative discipline", "not_early_careers", true},
		{"Inference Engineer", "Optimize model placement, scaling, and resource allocation", "not_early_careers", true},
		{"Forward Deployed Engineer", "Esprit de coopération élevé", "not_early_careers", true},
		{"Research Engineer", "Software engineers who mentor interns", "not_early_careers", true},
		{"Campus Recruiter, Early Careers Partnerships", "", "not_early_careers", false},
		{"Senior Engineer 2026", "", "not_early_careers", false},
		{"Electronic Trading Operations Engineer - 2026/2027 Grads", "", "graduate_scheme", false},
		{"Software Engineer, C++ - Graduate Opportunity", "", "graduate_scheme", false},
		{"Sales Development Representative - Summer 2027 Graduates (Boston)", "", "graduate_scheme", false},
		{"Campus Sourcer", "", "not_early_careers", false},
		{"FutureFocus: Quants 2027", "", "other_early_careers", true},
		{"Compilers Researcher", "During the internship, your work is reinforced with mentoring.", "summer_internship", true},
		{"Sales and Trading", "As a Sales and Trading intern, you'll work alongside our traders.", "summer_internship", true},
		{"Software Engineer", "Our degree apprenticeship combines a BSc with paid work.", "apprenticeship", true},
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
