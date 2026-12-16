package normalize

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"tadpole.work/tadpole/pkg/fetch"
	"tadpole.work/tadpole/pkg/source"
)

func fixtureJobs(t *testing.T, file string, src func(base string) source.Source) []source.RawJob {
	t.Helper()
	body, err := os.ReadFile("../source/testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
	defer srv.Close()
	res, err := src(srv.URL).Fetch(context.Background(), "x", "")
	if err != nil {
		t.Fatal(err)
	}
	return res.Jobs
}

func TestNormalizeFixtures(t *testing.T) {
	c := fetch.New()
	now := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		file string
		src  func(string) source.Source
		want map[string]struct{ typ, place string }
	}{
		{"greenhouse.json", func(b string) source.Source { return source.Greenhouse{Client: c, BaseURL: b} },
			map[string]struct{ typ, place string }{
				"Campus AI Researcher, PhD/Postdoc (Intern)": {"summer_internship", "gb:london"},
				"C++ Software Engineer | Trading Team":       {"not_early_careers", "gb:london"},
			}},
		{"lever.json", func(b string) source.Source { return source.Lever{Client: c, BaseURL: b} },
			map[string]struct{ typ, place string }{
				"Forward Deployed Software Engineer, Internship - UK Government": {"summer_internship", "gb:london"},
			}},
		{"ashby.json", func(b string) source.Source { return source.Ashby{Client: c, BaseURL: b} },
			map[string]struct{ typ, place string }{
				"Intern Engineer": {"summer_internship", "gb:london"},
			}},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			for _, raw := range fixtureJobs(t, tc.file, tc.src) {
				j, err := Normalize("c1", raw, now)
				if err != nil {
					t.Fatalf("%s: %v", raw.ExternalID, err)
				}
				if j.DescriptionMD == "" || strings.Contains(j.DescriptionMD, "<div") || strings.Contains(j.DescriptionMD, "<p>") {
					t.Errorf("%s: description not converted to markdown", j.Title)
				}
				if len(j.ContentHash) != 64 || len(j.DedupKey) != 64 || j.SimHash == 0 {
					t.Errorf("%s: hashes not set", j.Title)
				}
				if len(j.CountryCodes) == 0 {
					t.Errorf("%s: no country from %q", j.Title, j.LocationsRaw)
				}
				if w, ok := tc.want[j.Title]; ok {
					if j.RuleType != w.typ || !contains(j.PlaceIDs, w.place) {
						t.Errorf("%s: type=%s places=%v, want %s in %s", j.Title, j.RuleType, j.PlaceIDs, w.typ, w.place)
					}
				}
			}
		})
	}
}

func TestNormalizeRejectsBadPostings(t *testing.T) {
	now := time.Now()
	for _, raw := range []source.RawJob{
		{ExternalID: "", Title: "Intern", ApplyURL: "https://x.example/1"},
		{ExternalID: "1", Title: "  ", ApplyURL: "https://x.example/1"},
		{ExternalID: "1", Title: "Intern", ApplyURL: "javascript:alert(1)"},
	} {
		if _, err := Normalize("c1", raw, now); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: want ErrInvalid, got %v", raw, err)
		}
	}
}

func TestATSDeadlineWinsOverDescription(t *testing.T) {
	deadline := time.Date(2026, 12, 24, 23, 59, 0, 0, time.UTC)
	j, err := Normalize("c1", source.RawJob{
		ExternalID: "1", Title: "Spring Week", ApplyURL: "https://x.example/1",
		HTML: "<p>Applications close on 1 December 2026</p>", Deadline: &deadline,
	}, time.Now())
	if err != nil || j.ClosesAt == nil || !j.ClosesAt.Equal(deadline) {
		t.Fatalf("closes=%v err=%v", j.ClosesAt, err)
	}
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func TestATSCountryFillsVagueLocations(t *testing.T) {
	j, err := Normalize("c1", source.RawJob{
		ExternalID: "1", Title: "Intern", ApplyURL: "https://x.example/1", Locations: []string{"2 Locations"}, Country: "US",
	}, time.Now())
	if err != nil || !slices.Equal(j.CountryCodes, []string{"US"}) {
		t.Fatalf("countries=%v err=%v", j.CountryCodes, err)
	}
}
