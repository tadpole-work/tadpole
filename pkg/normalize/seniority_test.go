package normalize

import "testing"

func TestSeniority(t *testing.T) {
	for title, want := range map[string]string{
		"Software Engineering Intern":      "intern",
		"Summer Internship 2027":           "intern",
		"Senior Backend Engineer":          "senior",
		"Sr. Data Scientist":               "senior",
		"Staff Engineer":                   "lead",
		"Engineering Manager, Payments":    "lead",
		"Senior Manager, Risk":             "lead",
		"Graduate Software Engineer":       "entry",
		"Junior Developer":                 "entry",
		"Software Engineer":                "unspecified",
		"Vice President, Equity Research":  "lead",
		"Industrial Placement - Marketing": "intern",
	} {
		if got := Seniority(title); got != want {
			t.Errorf("Seniority(%q) = %q, want %q", title, got, want)
		}
	}
}
