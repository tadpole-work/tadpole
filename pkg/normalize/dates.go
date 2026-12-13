package normalize

import (
	"regexp"
	"strings"
	"time"
)

var (
	london = mustLoadLocation("Europe/London")

	deadlineCue = regexp.MustCompile(`(?i)(closing date|applications? (?:will )?close|deadline(?: for applications)?|apply by|apply before|closes|close on)\W{0,10}(?:is\s+|on\s+|by\s+)?(?:\w+day,?\s+)?`)
	ordinal     = regexp.MustCompile(`(?i)\b(\d{1,2})(st|nd|rd|th)\b`)
	dateFormats = []struct {
		re      *regexp.Regexp
		layouts []string
		hasYear bool
	}{
		{regexp.MustCompile(`^\d{4}-\d{2}-\d{2}`), []string{"2006-01-02"}, true},
		{regexp.MustCompile(`^\d{1,2}/\d{1,2}/\d{4}`), []string{"2/1/2006"}, true},
		{regexp.MustCompile(`(?i)^\d{1,2}\s+[a-z]{3,9}\.?,?\s+\d{4}`), []string{"2 January 2006", "2 Jan 2006"}, true},
		{regexp.MustCompile(`(?i)^[a-z]{3,9}\.?\s+\d{1,2},?\s+\d{4}`), []string{"January 2 2006", "Jan 2 2006"}, true},
		{regexp.MustCompile(`(?i)^\d{1,2}\s+[a-z]{3,9}\b`), []string{"2 January", "2 Jan"}, false},
		{regexp.MustCompile(`(?i)^[a-z]{3,9}\s+\d{1,2}\b`), []string{"January 2", "Jan 2"}, false},
	}
	openingCue = regexp.MustCompile(`(?i)(applications? (?:will )?(?:re)?open|opens? for applications|opening date|applications? launch(?:es)?)\W{0,10}(?:is\s+|on\s+|from\s+)?(?:\w+day,?\s+)?`)
	rollingRe  = regexp.MustCompile(`(?i)\b(on a rolling basis|rolling basis|rolling applications|reviewed (?:applications )?on a rolling|rolling recruitment)\b`)
)

func mustLoadLocation(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.UTC
	}
	return loc
}

func ParseDeadline(description string, ref time.Time) (closes *time.Time, rolling bool) {
	rolling = rollingRe.MatchString(description)
	for _, m := range deadlineCue.FindAllStringIndex(description, 10) {
		rest := description[m[1]:]
		if t, ok := parseDateAt(rest, ref); ok {
			return &t, rolling
		}
	}
	return nil, rolling
}

func ParseOpening(description string, ref time.Time) *time.Time {
	for _, m := range openingCue.FindAllStringIndex(description, 10) {
		if t, ok := parseDateAt(description[m[1]:], ref); ok {
			start := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, london)
			return &start
		}
	}
	return nil
}

func parseDateAt(s string, ref time.Time) (time.Time, bool) {
	if len(s) > 40 {
		s = s[:40]
	}
	s = ordinal.ReplaceAllString(strings.TrimSpace(s), "$1")
	for _, f := range dateFormats {
		raw := f.re.FindString(s)
		if raw == "" {
			continue
		}
		raw = strings.NewReplacer(",", "", ".", "").Replace(raw)
		raw = strings.Join(strings.Fields(raw), " ")
		for _, layout := range f.layouts {
			d, err := time.ParseInLocation(layout, titleCase(raw), london)
			if err != nil {
				continue
			}
			if !f.hasYear {
				d = withYearAfter(d, ref)
			}
			return time.Date(d.Year(), d.Month(), d.Day(), 23, 59, 59, 0, london), true
		}
	}
	return time.Time{}, false
}

func withYearAfter(d, ref time.Time) time.Time {
	ref = ref.In(london)
	t := time.Date(ref.Year(), d.Month(), d.Day(), 0, 0, 0, 0, london)
	if t.Before(time.Date(ref.Year(), ref.Month(), ref.Day(), 0, 0, 0, 0, london)) {
		t = t.AddDate(1, 0, 0)
	}
	return t
}

func titleCase(s string) string {
	words := strings.Fields(strings.ToLower(s))
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}
