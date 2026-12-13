package normalize

import (
	"slices"
	"testing"
)

func TestParseLocations(t *testing.T) {
	cases := []struct {
		in        []string
		places    []string
		countries []string
		remote    bool
	}{
		{[]string{"London"}, []string{"gb:london"}, []string{"GB"}, false},
		{[]string{"London, England, United Kingdom"}, []string{"gb:london"}, []string{"GB"}, false},
		{[]string{"London, Greater London, United Kingdom"}, []string{"gb:london"}, []string{"GB"}, false},
		{[]string{"London, Greater London"}, []string{"gb:london"}, []string{"GB"}, false},
		{[]string{"London  United Kingdom"}, []string{"gb:london"}, []string{"GB"}, false},
		{[]string{"Greater London"}, []string{"gb:london"}, []string{"GB"}, false},
		{[]string{"Remote (UK)"}, []string{"gb"}, []string{"GB"}, true},
		{[]string{"UK Remote"}, []string{"gb"}, []string{"GB"}, true},
		{[]string{"Milton Keynes"}, []string{"gb:milton-keynes"}, []string{"GB"}, false},
		{[]string{"London, New York, Montreal, Warsaw"}, []string{"ca", "gb:london", "pl", "us"}, []string{"CA", "GB", "PL", "US"}, false},
		{[]string{"San Francisco, CA"}, []string{"us"}, []string{"US"}, false},
		{[]string{"Toronto, ON, Canada"}, []string{"ca"}, []string{"CA"}, false},
		{[]string{"Hong Kong; Shanghai; Singapore"}, []string{"cn", "hk", "sg"}, []string{"CN", "HK", "SG"}, false},
		{[]string{"Hybrid", "London"}, []string{"gb:london"}, []string{"GB"}, false},
		{[]string{"Distributed"}, []string{}, []string{}, true},
		{[]string{"Edinburgh or Glasgow"}, []string{"gb:edinburgh", "gb:glasgow"}, []string{"GB"}, false},
		{[]string{"Remote - California"}, []string{"us"}, []string{"US"}, true},
		{[]string{"United Kingdom Locations"}, []string{"gb"}, []string{"GB"}, false},
		{[]string{"Sydney Or Melbourne"}, []string{"au"}, []string{"AU"}, false},
		{[]string{"Reykjavík, Reykjavík, Iceland"}, []string{"is"}, []string{"IS"}, false},
		{[]string{"Atlantis"}, []string{}, []string{}, false},
	}
	for _, c := range cases {
		got := ParseLocations(c.in)
		if !slices.Equal(got.PlaceIDs, c.places) || !slices.Equal(got.Countries, c.countries) || got.Remote != c.remote {
			t.Errorf("%q: places=%v countries=%v remote=%v", c.in, got.PlaceIDs, got.Countries, got.Remote)
		}
	}
}

func TestWorkMode(t *testing.T) {
	cases := []struct {
		hint string
		loc  Locations
		want string
	}{
		{"OnSite", Locations{}, "onsite"},
		{"hybrid", Locations{Remote: true}, "hybrid"},
		{"", Locations{Remote: true}, "remote"},
		{"", Locations{Remote: true, Hybrid: true}, "hybrid"},
		{"", Locations{}, "unknown"},
	}
	for _, c := range cases {
		if got := WorkMode(c.hint, c.loc); got != c.want {
			t.Errorf("WorkMode(%q, %+v) = %s, want %s", c.hint, c.loc, got, c.want)
		}
	}
}

func TestUKCityNamesAbroadAreNotTheUK(t *testing.T) {
	for raw, want := range map[string][]string{
		"US, NC, Durham":                {"US"},
		"Cambridge, MA":                 {"US"},
		"Birmingham, AL, United States": {"US"},
		"Durham, United Kingdom":        {"GB"},
		"Cambridge":                     {"GB"},
		"London or New York":            {"GB", "US"},
	} {
		got := ParseLocations([]string{raw}).Countries
		if !slices.Equal(got, want) {
			t.Errorf("%q: countries %v, want %v", raw, got, want)
		}
	}
}
