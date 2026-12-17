package insights

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"
)

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 9, 0, 0, 0, time.UTC) }

func TestTitleFamilyStripsYearsOnly(t *testing.T) {
	same := [][2]string{
		{"Summer Analyst 2026", "Summer Analyst 2027"},
		{"2026/27 Industrial Placement - Engineering", "Industrial Placement – Engineering 2027/28"},
		{"Graduate Programme 2026-2027 (London)", "Graduate Programme 2027–2028 (London)"},
		{"Technology Intern, Summer '26", "Technology Intern - Summer ’27"},
		{"FY26 Spring Week", "FY27 Spring Week"},
		{"Software Engineer Intern - Class of 2027", "Software Engineer Intern Class of 2028"},
	}
	for _, p := range same {
		if a, b := TitleFamily(p[0]), TitleFamily(p[1]); a != b {
			t.Errorf("%q -> %q, %q -> %q: want equal", p[0], a, p[1], b)
		}
	}
	different := [][2]string{
		{"Graduate Programme September 2026 intake", "Graduate Programme January 2027 intake"},
		{"Summer Analyst London", "Summer Analyst New York"},
		{"Summer Analyst", "Winter Analyst"},
		{"Software Engineer II", "Software Engineer III"},
	}
	for _, p := range different {
		if TitleFamily(p[0]) == TitleFamily(p[1]) {
			t.Errorf("%q and %q must stay different programmes", p[0], p[1])
		}
	}
	if got := TitleFamily("Section 2000 Analyst"); got != "section analyst" {
		t.Errorf("got %q", got)
	}
}

func TestProgrammesGroupCyclesAndCensor(t *testing.T) {
	tracked := map[string]time.Time{"acme": day(2023, time.September, 1)}
	ps := []Posting{
		{CompanyID: "acme", Company: "Acme", Title: "Summer Intern 2024", OpportunityType: "summer_internship", FirstSeen: day(2023, time.September, 2)},
		{CompanyID: "acme", Company: "Acme", Title: "Summer Intern 2024 ", OpportunityType: "summer_internship", FirstSeen: day(2023, time.September, 20)},
		{CompanyID: "acme", Company: "Acme", Title: "Summer Intern 2025", OpportunityType: "summer_internship", FirstSeen: day(2024, time.September, 10)},
		{CompanyID: "acme", Company: "Acme", Title: "Summer Intern 2026", OpportunityType: "summer_internship", FirstSeen: day(2025, time.September, 14), Open: true},
		{CompanyID: "acme", Company: "Acme", Title: "Summer Intern 2026", OpportunityType: "placement", FirstSeen: day(2025, time.October, 1)},
		{CompanyID: "acme", Company: "Acme", Title: "Senior Engineer", OpportunityType: "not_early_careers", FirstSeen: day(2025, time.October, 1)},
	}
	got := Programmes(ps, tracked)
	if len(got) != 2 {
		t.Fatalf("programmes: %+v", got)
	}
	intern := got[1]
	if intern.OpportunityType != "summer_internship" || !intern.Open || len(intern.Openings) != 3 || !intern.Openings[0].Censored || intern.Openings[1].Censored {
		t.Fatalf("intern programme: %+v", intern)
	}
	if _, ok := Predict(intern, day(2025, time.December, 1)); ok {
		t.Fatal("an open programme must not get a prediction")
	}
}

func TestPredictUsesMedianShiftedByAYear(t *testing.T) {
	p := Programme{Openings: []Opening{{At: day(2022, time.March, 1)}, {At: day(2023, time.March, 20)}, {At: day(2024, time.March, 5)}}}
	pr, ok := Predict(p, day(2024, time.June, 1))
	if !ok || !pr.At.Equal(day(2025, time.March, 5)) || pr.Basis != 3 {
		t.Fatalf("prediction %v %d %v", pr.At, pr.Basis, ok)
	}
	p = Programme{Openings: []Opening{{At: day(2022, time.December, 28)}, {At: day(2024, time.January, 3)}}}
	pr, _ = Predict(p, day(2024, time.June, 1))
	if d := pr.At.Sub(day(2024, time.December, 31)); d < -24*time.Hour || d > 24*time.Hour {
		t.Fatalf("new-year prediction %v", pr.At)
	}
	p = Programme{Openings: []Opening{{At: day(2022, time.March, 1)}}}
	if pr, _ := Predict(p, day(2025, time.July, 1)); !pr.At.Equal(day(2026, time.March, 1)) {
		t.Fatalf("rolled prediction %v", pr.At)
	}
	if _, ok := Predict(Programme{Openings: []Opening{{At: day(2024, time.March, 1), Censored: true}}}, day(2024, time.June, 1)); ok {
		t.Fatal("censored-only history must not predict")
	}
	p = Programme{Openings: []Opening{{At: day(2023, time.March, 1)}, {At: day(2024, time.April, 2), Censored: true}}}
	if pr, _ := Predict(p, day(2024, time.June, 1)); !pr.At.Equal(day(2025, time.March, 1)) {
		t.Fatalf("prediction after a censored cycle %v", pr.At)
	}
}

func TestBacktestHandCases(t *testing.T) {
	progs := []Programme{
		{Key: "a", Openings: []Opening{{At: day(2022, time.March, 1)}, {At: day(2023, time.March, 8)}, {At: day(2024, time.April, 1)}}},
		{Key: "b", Openings: []Opening{{At: day(2023, time.October, 1), Censored: true}, {At: day(2024, time.October, 1)}}},
		{Key: "c", Openings: []Opening{{At: day(2024, time.January, 10)}}},
	}
	r := Backtest(progs)
	if r.Programmes != 1 || r.Cases != 2 || r.Within != 1 || r.Share != 0.5 {
		t.Fatalf("backtest %+v", r)
	}
}

func TestBacktestSynthetic(t *testing.T) {
	r := Backtest(synthetic(400, 4, rand.New(rand.NewPCG(1, 2))))
	t.Logf("synthetic backtest: %d programmes, %d cases, %d within 14 days (%.1f%%), median error %.1f days",
		r.Programmes, r.Cases, r.Within, 100*r.Share, r.MedianError.Hours()/24)
	if r.Programmes != 400 || r.Cases != 1200 {
		t.Fatalf("cases %+v", r)
	}
	if r.Share < 0.70 || r.Share > 0.95 {
		t.Fatalf("share %.3f outside the expected band for this generator", r.Share)
	}
	again := Backtest(synthetic(400, 4, rand.New(rand.NewPCG(1, 2))))
	if again.Within != r.Within || again.MedianError != r.MedianError {
		t.Fatal("backtest is not deterministic")
	}
}

func synthetic(n, years int, rng *rand.Rand) []Programme {
	var out []Programme
	for i := range n {
		base := day(2021, time.January, 1).AddDate(0, 0, rng.IntN(365))
		spread := 4
		if i%5 == 0 {
			spread = 30
		}
		p := Programme{Key: fmt.Sprint(i)}
		for y := range years {
			jitter := rng.IntN(2*spread+1) - spread
			p.Openings = append(p.Openings, Opening{At: base.AddDate(y, 0, jitter)})
		}
		out = append(out, p)
	}
	return out
}

func TestSalaryCells(t *testing.T) {
	var ps []SalaryPosting
	for i := range 21 {
		ps = append(ps, SalaryPosting{Function: "engineering", Level: "entry", Country: "GB", Currency: "GBP", Period: "year",
			MinMinor: int64(30_000+1_000*i) * 100, MaxMinor: int64(34_000+1_000*i) * 100, FirstSeen: day(2026, time.January, 1+i)})
	}
	ps[0].Period, ps[0].MinMinor, ps[0].MaxMinor = "month", 2_500*100, 0
	for range 5 {
		ps = append(ps, SalaryPosting{Function: "engineering", Level: "entry", Country: "GB", Currency: "USD", Period: "year", MinMinor: 90_000 * 100, FirstSeen: day(2026, time.June, 1)})
	}
	for range MinSample - 1 {
		ps = append(ps, SalaryPosting{Function: "data", Level: "entry", Country: "GB", Currency: "GBP", Period: "hour", MinMinor: 20 * 100, FirstSeen: day(2026, time.June, 1)})
	}
	cells := Cells(ps, MinSample)
	if len(cells) != 1 {
		t.Fatalf("cells: %+v", cells)
	}
	c := cells[0]
	if c.N != 21 || c.Currency != "GBP" || c.MedianMinor != 42_000*100 || !c.From.Equal(day(2026, time.January, 1)) || !c.To.Equal(day(2026, time.January, 21)) {
		t.Fatalf("cell %+v", c)
	}
	if _, ok := Find(cells, "data", "entry", "GB"); ok {
		t.Fatal("a cell under the minimum sample must be hidden")
	}
	if got, ok := Find(cells, "engineering", "entry", "GB"); !ok || got.Currency != "GBP" {
		t.Fatalf("find %+v", got)
	}
	for period, want := range map[string]int64{"hour": 2080, "day": 260, "week": 52, "month": 12, "year": 1} {
		if v, ok := (SalaryPosting{Period: period, MinMinor: 100}).Annual(); !ok || v != 100*want {
			t.Errorf("%s: %d", period, v)
		}
	}
	if _, ok := (SalaryPosting{Period: "fortnight", MinMinor: 100}).Annual(); ok {
		t.Error("unknown period must not count")
	}
}
