package normalize

import (
	"testing"
	"time"
)

func TestParseDeadline(t *testing.T) {
	ref := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		desc    string
		want    string
		rolling bool
	}{
		{"Applications close on 1 December 2026.", "2026-12-01", false},
		{"Closing date: 15/01/2027", "2027-01-15", false},
		{"Deadline: Friday, 5th December", "2026-12-05", false},
		{"Apply by January 10, 2027", "2027-01-10", false},
		{"Applications close 3 March. We review applications on a rolling basis.", "2027-03-03", true},
		{"The deadline is 2026-12-31", "2026-12-31", false},
		{"We recruit on a rolling basis, so apply early.", "", true},
		{"Join our team of 25 engineers.", "", false},
	}
	for _, c := range cases {
		got, rolling := ParseDeadline(c.desc, ref)
		gotStr := ""
		if got != nil {
			gotStr = got.Format("2006-01-02")
			if got.In(london).Hour() != 23 {
				t.Errorf("%q: want end of day UK time, got %v", c.desc, got)
			}
		}
		if gotStr != c.want || rolling != c.rolling {
			t.Errorf("%q: got %q rolling=%v, want %q rolling=%v", c.desc, gotStr, rolling, c.want, c.rolling)
		}
	}
}
