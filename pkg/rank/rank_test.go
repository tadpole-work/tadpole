package rank

import (
	"testing"
	"time"

	"tadpole.work/tadpole/pkg/notify"
	"tadpole.work/tadpole/pkg/store"
)

var now = time.Date(2026, time.December, 14, 8, 0, 0, 0, time.UTC)

func summary(id, company, title, role string, years []string, sponsorship string) store.JobSummary {
	return store.JobSummary{ID: id, CompanyID: company, Title: title, Locations: []string{"London"},
		FirstSeenAt: now.Add(-10 * 24 * time.Hour),
		Careers:     store.Careers{RoleType: role, YearEligibility: years, Sponsorship: sponsorship}}
}

func ids(scored []Scored) []string {
	out := make([]string, 0, len(scored))
	for _, s := range scored {
		out = append(out, s.Job.ID)
	}
	return out
}

func TestEligibility(t *testing.T) {
	p := Profile{YearGroup: "first", NeedsSponsorship: true}
	tests := []struct {
		name string
		job  store.JobSummary
		want bool
	}{
		{"first-year spring week", summary("1", "c", "Spring Week", "spring_week", []string{"first"}, "unknown"), true},
		{"no stated year", summary("2", "c", "Insight", "insight", nil, "unknown"), true},
		{"wrong year", summary("3", "c", "Intern", "internship", []string{"penultimate"}, "unknown"), false},
		{"no sponsorship", summary("4", "c", "Spring Week", "spring_week", []string{"first"}, "no"), false},
		{"not early careers", summary("5", "c", "Senior Engineer", "none", nil, "yes"), false},
		{"untagged", summary("6", "c", "Something", "", nil, "unknown"), false},
	}
	for _, tc := range tests {
		if got := Eligible(p, tc.job); got != tc.want {
			t.Errorf("%s: eligible = %v, want %v", tc.name, got, tc.want)
		}
	}
	if Eligible(Profile{RoleTypes: []string{"internship"}}, summary("7", "c", "Spring Week", "spring_week", nil, "unknown")) {
		t.Error("role type preferences should filter")
	}
}

func TestStudentPathRejectsSeniorRoles(t *testing.T) {
	p := Profile{Path: PathStudent, YearGroup: "first"}
	tests := []struct {
		name      string
		seniority string
		want      bool
	}{
		{"senior", "senior", false},
		{"lead", "lead", false},
		{"executive", "executive", false},
		{"unspecified", "unspecified", true},
		{"intern", "intern", true},
	}
	for _, tc := range tests {
		j := summary("1", "c", "Engineer", "internship", nil, "unknown")
		j.Seniority = tc.seniority
		if got := Eligible(p, j); got != tc.want {
			t.Errorf("%s: eligible = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestRankUsesKeywordsDeadlinesAndFeedback(t *testing.T) {
	soon := now.Add(3 * 24 * time.Hour)
	jobs := []store.JobSummary{
		summary("plain", "acme", "Operations Spring Week", "spring_week", nil, "unknown"),
		summary("keyword", "acme", "Technology Spring Week", "spring_week", nil, "unknown"),
		summary("closing", "beta", "Markets Spring Week", "spring_week", nil, "unknown"),
		summary("disliked-company", "gamma", "Operations Insight Programme", "spring_week", nil, "unknown"),
		summary("dismissed", "delta", "Data Spring Week", "spring_week", nil, "unknown"),
	}
	jobs[2].ClosesAt = &soon
	history := []Feedback{
		{JobID: "old", CompanyID: "gamma", Title: "Sales Graduate", Action: notify.ActionNotForMe},
		{JobID: "dismissed", CompanyID: "delta", Title: "Data Spring Week", Action: notify.ActionNotForMe},
	}
	got := ids(Default{}.Rank(Profile{Keywords: []string{"technology"}}, history, jobs, now))
	want := []string{"keyword", "closing", "plain", "disliked-company"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestSimilarTitlesToDismissedRolesSinkAndSavedOnesRise(t *testing.T) {
	jobs := []store.JobSummary{
		summary("sales", "a", "Sales Spring Week", "spring_week", nil, "unknown"),
		summary("eng", "b", "Engineering Spring Week", "spring_week", nil, "unknown"),
	}
	history := []Feedback{
		{JobID: "x", CompanyID: "z", Title: "Sales and Trading Spring Week", Action: notify.ActionNotForMe},
		{JobID: "y", CompanyID: "z", Title: "Software Engineering Spring Week", Action: notify.ActionSave},
	}
	got := ids(Default{}.Rank(Profile{}, history, jobs, now))
	if got[0] != "eng" {
		t.Fatalf("got %v", got)
	}
}

func TestGeneralEligibility(t *testing.T) {
	p := Profile{Path: PathGeneral, Functions: []string{"engineering"}, Levels: []string{"senior", "lead"},
		Countries: []string{"GB"}, Remote: true, RemoteRegions: []string{"europe"},
		MinSalaryMinor: 80_000_00, SalaryCurrency: "GBP", BlockedCompanies: []string{"blocked"}}
	base := func() store.JobSummary {
		return store.JobSummary{ID: "j", CompanyID: "co", Title: "Senior Backend Engineer", CountryCodes: []string{"GB"},
			WorkMode: "hybrid", Seniority: "senior", Function: "engineering", Careers: store.Careers{RoleType: "none", Sponsorship: "unknown"}}
	}
	tests := []struct {
		name string
		edit func(*store.JobSummary)
		want bool
	}{
		{"matches", func(*store.JobSummary) {}, true},
		{"not early careers is fine on the general path", func(j *store.JobSummary) { j.RoleType = "none" }, true},
		{"wrong level", func(j *store.JobSummary) { j.Seniority = "entry" }, false},
		{"wrong function", func(j *store.JobSummary) { j.Function = "sales" }, false},
		{"wrong country", func(j *store.JobSummary) { j.CountryCodes = []string{"US"} }, false},
		{"unknown location passes", func(j *store.JobSummary) { j.CountryCodes = nil }, true},
		{"remote in Europe", func(j *store.JobSummary) {
			j.WorkMode, j.CountryCodes, j.Regions = "remote", []string{"DE"}, []string{"DE", "europe"}
		}, true},
		{"remote in the US only", func(j *store.JobSummary) {
			j.WorkMode, j.CountryCodes, j.Regions = "remote", []string{"US"}, []string{"US"}
		}, false},
		{"remote anywhere", func(j *store.JobSummary) {
			j.WorkMode, j.CountryCodes, j.Regions = "remote", nil, []string{"worldwide"}
		}, true},
		{"stated salary too low", func(j *store.JobSummary) {
			j.Salary = &store.Salary{MinMinor: 60_000_00, MaxMinor: 70_000_00, Currency: "GBP", Period: "year"}
		}, false},
		{"stated salary high enough", func(j *store.JobSummary) {
			j.Salary = &store.Salary{MinMinor: 75_000_00, MaxMinor: 95_000_00, Currency: "GBP", Period: "year"}
		}, true},
		{"salary in another currency is not compared", func(j *store.JobSummary) {
			j.Salary = &store.Salary{MinMinor: 50_000_00, MaxMinor: 60_000_00, Currency: "USD", Period: "year"}
		}, true},
		{"blocked employer", func(j *store.JobSummary) { j.CompanyID = "blocked" }, false},
	}
	for _, tt := range tests {
		j := base()
		tt.edit(&j)
		if got := Eligible(p, j); got != tt.want {
			t.Errorf("%s: Eligible = %v, want %v", tt.name, got, tt.want)
		}
	}
	student := Profile{Path: PathStudent, Countries: []string{"GB"}}
	if Eligible(student, base()) {
		t.Error("the student path still needs an early-careers role")
	}
}
