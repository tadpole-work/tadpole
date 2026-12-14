package rank

import (
	"strings"
	"unicode"
)

func Collapse(scored []Scored) []Scored {
	out := make([]Scored, 0, len(scored))
	index := map[string]int{}
	for _, s := range scored {
		key := roleKey(s)
		i, seen := index[key]
		if !seen {
			index[key] = len(out)
			s.Job.Locations = append([]string(nil), s.Job.Locations...)
			out = append(out, s)
			continue
		}
		first := &out[i]
		first.Also = append(first.Also, s.Job.ID)
		for _, l := range s.Job.Locations {
			if !containsFold(first.Job.Locations, l) {
				first.Job.Locations = append(first.Job.Locations, l)
			}
		}
		for _, c := range s.Job.CountryCodes {
			if !containsFold(first.Job.CountryCodes, c) {
				first.Job.CountryCodes = append(first.Job.CountryCodes, c)
			}
		}
	}
	return out
}

func roleKey(s Scored) string {
	j := s.Job
	drop := map[string]bool{}
	for _, l := range j.Locations {
		for _, w := range words(l) {
			drop[w] = true
		}
	}
	var kept []string
	for _, w := range words(j.Title) {
		if !drop[w] {
			kept = append(kept, w)
		}
	}
	return strings.Join([]string{j.CompanyID, strings.Join(kept, " "), j.RoleType, j.Seniority}, "|")
}

func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

func containsFold(list []string, v string) bool {
	for _, x := range list {
		if strings.EqualFold(x, v) {
			return true
		}
	}
	return false
}
