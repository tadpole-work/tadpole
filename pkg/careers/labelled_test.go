package careers

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"tadpole.work/tadpole/pkg/normalize"
)

type labelled struct {
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Locations   []string  `json:"locations"`
	Seen        string    `json:"seen"`
	Type        string    `json:"type"`
	Role        string    `json:"role"`
	Years       []string  `json:"years"`
	Countries   *[]string `json:"countries"`
	Level       string    `json:"level"`
	Known       string    `json:"known"`
}

var labelledSeen = time.Date(2026, time.December, 16, 9, 0, 0, 0, time.UTC)

func TestLabelledPostings(t *testing.T) {
	f, err := os.Open("testdata/labelled.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	checked, wrong := map[string]int{}, map[string]int{}
	scanner := bufio.NewScanner(f)
	for line := 1; scanner.Scan(); line++ {
		var c labelled
		if err := json.Unmarshal(scanner.Bytes(), &c); err != nil {
			t.Fatalf("line %d: %v", line, err)
		}
		seen := labelledSeen
		if c.Seen != "" {
			if seen, err = time.Parse(time.DateOnly, c.Seen); err != nil {
				t.Fatalf("line %d: %v", line, err)
			}
		}
		cls := normalize.Classify(c.Title, c.Description)
		tags := Tag(Posting{Title: c.Title, Description: c.Description, OpportunityType: cls.Type, Seen: seen})
		countries := normalize.ParseLocations(c.Locations).Countries
		var misses []string
		check := func(field string, want, got any, skip bool) {
			if skip {
				return
			}
			checked[field]++
			if fmt.Sprint(want) != fmt.Sprint(got) {
				wrong[field]++
				misses = append(misses, fmt.Sprintf("%s = %v, want %v", field, got, want))
			}
		}
		check("type", c.Type, cls.Type, c.Type == "")
		check("role", c.Role, tags.RoleType, c.Role == "")
		check("years", c.Years, tags.YearEligibility, c.Years == nil)
		if c.Countries != nil {
			check("countries", sorted(*c.Countries), sorted(countries), false)
		}
		check("level", c.Level, normalize.Seniority(c.Title), c.Level == "")
		switch {
		case c.Known != "" && len(misses) == 0:
			t.Errorf("line %d %q now passes; remove its known note", line, c.Title)
		case c.Known != "":
			t.Logf("line %d %q known miss (%s): %v", line, c.Title, c.Known, misses)
		case len(misses) > 0:
			t.Errorf("line %d %q: %v", line, c.Title, misses)
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"type", "role", "years", "countries", "level"} {
		t.Logf("%s: %d/%d right", field, checked[field]-wrong[field], checked[field])
	}
}

func sorted(s []string) []string {
	s = slices.Clone(s)
	slices.Sort(s)
	if s == nil {
		return []string{}
	}
	return s
}
