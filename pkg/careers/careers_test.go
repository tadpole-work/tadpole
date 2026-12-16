package careers

import (
	"slices"
	"testing"
	"time"
)

var autumn2026 = time.Date(2026, time.October, 1, 9, 0, 0, 0, time.UTC)

func TestTag(t *testing.T) {
	tests := []struct {
		name        string
		posting     Posting
		role        string
		years       []string
		opens       string
		sponsorship string
	}{
		{
			name: "bank spring week for first years",
			posting: Posting{Title: "2027 Spring Week - Markets", OpportunityType: "spring_week",
				Description: "Our Spring Week is open to first-year students on a three-year degree. Applications open on 14 October 2026. Unfortunately we are unable to offer visa sponsorship for this programme."},
			role: RoleSpringWeek, years: []string{YearFirst}, opens: "2026-10-14", sponsorship: SponsorNo,
		},
		{
			name: "insight day falls back to first and second years",
			posting: Posting{Title: "Technology Insight Day", OpportunityType: "spring_week",
				Description: "Spend a day with our engineers."},
			role: RoleInsight, years: []string{YearFirst, YearSecond}, sponsorship: SponsorUnknown,
		},
		{
			name:    "new college grad year means final years only",
			posting: Posting{Title: "PCB Design Engineer - New College Grad 2027", OpportunityType: "graduate_scheme"},
			role:    RoleGradScheme, years: []string{YearFinal}, sponsorship: SponsorUnknown,
		},
		{
			name: "summer internship with a graduation year",
			posting: Posting{Title: "Software Engineering Summer Intern 2027", OpportunityType: "summer_internship",
				Description: "You are graduating in 2028 with a degree in Computer Science. Visa sponsorship is available for this role."},
			role: RoleInternship, years: []string{YearPenultimate}, sponsorship: SponsorYes,
		},
		{
			name: "internship explicitly for penultimate and first years",
			posting: Posting{Title: "Quant Research Internship", OpportunityType: "summer_internship",
				Description: "We welcome penultimate-year and 1st year students. We can sponsor Skilled Worker visas."},
			role: RoleInternship, years: []string{YearFirst, YearPenultimate}, sponsorship: SponsorYes,
		},
		{
			name: "industrial placement defaults to second and penultimate years",
			posting: Posting{Title: "Industrial Placement - Data", OpportunityType: "placement",
				Description: "A 12-month year in industry. You must have the right to work in the UK without the need for sponsorship."},
			role: RolePlacement, years: []string{YearSecond, YearPenultimate}, sponsorship: SponsorNo,
		},
		{
			name: "graduate scheme for final years and recent graduates",
			posting: Posting{Title: "Technology Graduate Programme 2027", OpportunityType: "graduate_scheme",
				Description: "Open to final year students and recent graduates. Applications will open from Monday 2nd November."},
			role: RoleGradScheme, years: []string{YearFinal, YearGraduate}, opens: "2026-11-02", sponsorship: SponsorUnknown,
		},
		{
			name: "class of graduates already out",
			posting: Posting{Title: "Graduate Software Engineer", OpportunityType: "graduate_scheme",
				Description: "For the class of 2025 and 2026."},
			role: RoleGradScheme, years: []string{YearGraduate}, sponsorship: SponsorUnknown,
		},
		{
			name: "apprenticeship has its own role type",
			posting: Posting{Title: "Degree Apprenticeship - Cyber", OpportunityType: "apprenticeship",
				Description: "Study while you work."},
			role: RoleApprentice, years: []string{}, sponsorship: SponsorUnknown,
		},
		{
			name: "senior role is not early careers",
			posting: Posting{Title: "Senior Backend Engineer", OpportunityType: "not_early_careers",
				Description: "We don't currently sponsor visas."},
			role: RoleNotEarly, years: []string{}, sponsorship: SponsorNo,
		},
		{
			name: "closing date is not an opening date",
			posting: Posting{Title: "Summer Internship", OpportunityType: "summer_internship",
				Description: "Applications close on 30 November 2026."},
			role: RoleInternship, years: []string{YearPenultimate}, sponsorship: SponsorUnknown,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.posting.Seen = autumn2026
			got := Tag(tc.posting)
			if got.RoleType != tc.role {
				t.Errorf("role = %q, want %q", got.RoleType, tc.role)
			}
			if !slices.Equal(got.YearEligibility, tc.years) {
				t.Errorf("years = %q, want %q", got.YearEligibility, tc.years)
			}
			if got.Sponsorship != tc.sponsorship {
				t.Errorf("sponsorship = %q, want %q", got.Sponsorship, tc.sponsorship)
			}
			gotOpens := ""
			if got.OpensAt != nil {
				gotOpens = got.OpensAt.Format(time.DateOnly)
			}
			if gotOpens != tc.opens {
				t.Errorf("opens = %q, want %q", gotOpens, tc.opens)
			}
		})
	}
}

func TestYearsGraduatingIn(t *testing.T) {
	spring := time.Date(2027, time.March, 1, 0, 0, 0, 0, time.UTC)
	for year, want := range map[int][]string{
		2027: {YearFinal}, 2028: {YearPenultimate}, 2029: {YearFirst, YearSecond}, 2030: {YearFirst},
		2026: {YearGraduate}, 2035: nil,
	} {
		if got := yearsGraduatingIn(year, spring); !slices.Equal(got, want) {
			t.Errorf("yearsGraduatingIn(%d) = %q, want %q", year, got, want)
		}
	}
}
