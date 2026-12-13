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
