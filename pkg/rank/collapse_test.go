package rank

import (
	"slices"
	"testing"

	"tadpole.work/tadpole/pkg/store"
)

func TestCollapseMergesTheSameRoleAcrossLocations(t *testing.T) {
	j := func(id, company, title, loc, country string) Scored {
		return Scored{Job: store.JobSummary{ID: id, CompanyID: company, Title: title, Locations: []string{loc},
			CountryCodes: []string{country}, RoleType: "grad_scheme", Seniority: "entry"}}
	}
	in := []Scored{
		j("1", "acme", "Graduate Analyst - London", "London, UK", "GB"),
		j("2", "acme", "Software Engineer", "London, UK", "GB"),
		j("3", "acme", "Graduate Analyst - Manchester", "Manchester, UK", "GB"),
		j("4", "other", "Graduate Analyst - London", "London, UK", "GB"),
		j("5", "acme", "Graduate Analyst (Dublin)", "Dublin, Ireland", "IE"),
		j("6", "acme", "Graduate Analyst - London", "London, UK", "GB"),
	}
	in[5].Job.Seniority = "senior"
	got := Collapse(in)
	ids := make([]string, 0, len(got))
	for _, s := range got {
		ids = append(ids, s.Job.ID)
	}
	if !slices.Equal(ids, []string{"1", "2", "4", "6"}) {
		t.Fatalf("kept %v", ids)
	}
	first := got[0]
	if !slices.Equal(first.Also, []string{"3", "5"}) || !slices.Equal(first.Job.Locations, []string{"London, UK", "Manchester, UK", "Dublin, Ireland"}) ||
		!slices.Equal(first.Job.CountryCodes, []string{"GB", "IE"}) {
		t.Fatalf("merged: %+v", first)
	}
	if !slices.Equal(in[0].Job.Locations, []string{"London, UK"}) {
		t.Fatal("Collapse changed its input")
	}
}
