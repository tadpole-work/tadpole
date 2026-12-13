package normalize

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type Salary struct {
	MinMinor int64
	MaxMinor int64
	Currency string
	Period   string
}

var (
	money  = `(£|GBP\s?|US\$|USD\s?|CA\$|C\$|CAD\s?|\$)\s?(\d{1,3}(?:,\d{3})+|\d+(?:\.\d{1,2})?)\s?(k\b|K\b)?`
	salary = regexp.MustCompile(money + `(?:\s*(?:-|–|—|to)\s*(?:` + money + `|(\d{1,3}(?:,\d{3})+|\d+(?:\.\d{1,2})?)\s?(k\b|K\b)?))?`)

	magnitudeAfter = regexp.MustCompile(`^\s*(?i:m\b|mn\b|bn\b|b\b|million|billion)`)
	periods        = []struct {
		re     *regexp.Regexp
		period string
	}{
		{regexp.MustCompile(`(?i)^.{0,40}?(per hour|an hour|/\s?h(ou)?r\b|hourly)`), "hour"},
		{regexp.MustCompile(`(?i)^.{0,40}?(per day|a day|/\s?day\b|daily)`), "day"},
		{regexp.MustCompile(`(?i)^.{0,40}?(per week|a week|/\s?w(ee)?k\b|weekly|\bp\.?w\b)`), "week"},
		{regexp.MustCompile(`(?i)^.{0,40}?(per month|a month|/\s?mo(nth)?\b|monthly|\bpcm\b)`), "month"},
		{regexp.MustCompile(`(?i)^.{0,40}?(per annum|per year|a year|/\s?y(ea)?r\b|annual|annually|\bp\.?a\b|pro[- ]rata)`), "year"},
	}
	plausible = map[string][2]int64{
		"hour": {5, 500}, "day": {40, 3_000}, "week": {100, 10_000}, "month": {500, 50_000}, "year": {5_000, 1_000_000},
	}
)

func ParseSalary(salaryText, description string, countries []string) *Salary {
	for _, text := range []string{salaryText, description} {
		if s := firstSalary(text, countries); s != nil {
			return s
		}
	}
	return nil
}

func firstSalary(text string, countries []string) *Salary {
	for _, m := range salary.FindAllStringSubmatchIndex(text, 20) {
		g := func(i int) string {
			if m[2*i] < 0 {
				return ""
			}
			return text[m[2*i]:m[2*i+1]]
		}
		if magnitudeAfter.MatchString(text[m[1]:]) {
			continue
		}
		currency := currencyOf(g(1), countries)
		if currency == "" {
			continue
		}
		lo := minorUnits(g(2), g(3))
		hi := lo
		switch {
		case g(5) != "":
			hi = minorUnits(g(5), g(6))
		case g(7) != "":
			hi = minorUnits(g(7), g(8))
		}
		if lo <= 0 || hi < lo {
			continue
		}
		period := ""
		for _, p := range periods {
			if p.re.MatchString(text[m[1]:]) {
				period = p.period
				break
			}
		}
		if period == "" && lo >= 10_000*100 {
			period = "year"
		}
		bounds, ok := plausible[period]
		if !ok || lo < bounds[0]*100 || hi > bounds[1]*100 {
			continue
		}
		return &Salary{MinMinor: lo, MaxMinor: hi, Currency: currency, Period: period}
	}
	return nil
}

func currencyOf(sym string, countries []string) string {
	switch strings.TrimSpace(sym) {
	case "£", "GBP":
		return "GBP"
	case "US$", "USD":
		return "USD"
	case "CA$", "C$", "CAD":
		return "CAD"
	case "$":
		if slices.Equal(countries, []string{"CA"}) {
			return "CAD"
		}
		return "USD"
	}
	return ""
}

func minorUnits(num, k string) int64 {
	f, err := strconv.ParseFloat(strings.ReplaceAll(num, ",", ""), 64)
	if err != nil {
		return 0
	}
	if k != "" {
		f *= 1000
	}
	return int64(f*100 + 0.5)
}
