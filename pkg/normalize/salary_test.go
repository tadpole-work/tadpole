package normalize

import "testing"

func TestParseSalary(t *testing.T) {
	gb := []string{"GB"}
	cases := []struct {
		field, desc string
		countries   []string
		want        *Salary
	}{
		{"", "Salary: £25,000 - £30,000 per annum", gb, &Salary{2_500_000, 3_000_000, "GBP", "year"}},
		{"", "We pay £28k–£32k plus bonus", gb, &Salary{2_800_000, 3_200_000, "GBP", "year"}},
		{"", "£500 per week for 10 weeks", gb, &Salary{50_000, 50_000, "GBP", "week"}},
		{"", "£4,000 per month (pro-rata)", gb, &Salary{400_000, 400_000, "GBP", "month"}},
		{"$45 - $55/hr", "", []string{"US"}, &Salary{4_500, 5_500, "USD", "hour"}},
		{"", "$7,000 per month", []string{"CA"}, &Salary{700_000, 700_000, "CAD", "month"}},
		{"", "CA$90,000 to 110,000", []string{"CA", "US"}, &Salary{9_000_000, 11_000_000, "CAD", "year"}},
		{"", "We raised £50m and have 200 staff", gb, nil},
		{"", "Our customers saved $3 billion last year", nil, nil},
		{"", "A £200 equipment budget", gb, nil},
		{"", "Competitive salary", gb, nil},
	}
	for _, c := range cases {
		got := ParseSalary(c.field, c.desc, c.countries)
		switch {
		case c.want == nil && got != nil:
			t.Errorf("%q: want nil, got %+v", c.field+c.desc, *got)
		case c.want != nil && (got == nil || *got != *c.want):
			t.Errorf("%q: want %+v, got %+v", c.field+c.desc, *c.want, got)
		}
	}
}
