package insights

import (
	"cmp"
	"slices"
	"time"
)

const MinSample = 20

var PeriodsPerYear = map[string]int64{
	"year":  1,
	"month": 12,
	"week":  52,
	"day":   5 * 52,
	"hour":  40 * 52,
}

type SalaryPosting struct {
	Function  string
	Level     string
	Country   string
	Currency  string
	Period    string
	MinMinor  int64
	MaxMinor  int64
	FirstSeen time.Time
}

func (p SalaryPosting) Annual() (int64, bool) {
	mult, ok := PeriodsPerYear[p.Period]
	if !ok || p.MinMinor <= 0 {
		return 0, false
	}
	mid := p.MinMinor
	if p.MaxMinor > p.MinMinor {
		mid = p.MinMinor + (p.MaxMinor-p.MinMinor)/2
	}
	return mid * mult, true
}

type CellKey struct {
	Function string `json:"function"`
	Level    string `json:"level"`
	Country  string `json:"country"`
	Currency string `json:"currency"`
}

type Cell struct {
	CellKey
	MedianMinor int64     `json:"medianMinor"`
	N           int       `json:"n"`
	From        time.Time `json:"from"`
	To          time.Time `json:"to"`
}

func Cells(postings []SalaryPosting, minSample int) []Cell {
	type acc struct {
		vals     []int64
		from, to time.Time
	}
	groups := map[CellKey]*acc{}
	for _, p := range postings {
		v, ok := p.Annual()
		if !ok || p.Function == "" || p.Function == "other" || p.Level == "" || p.Level == "unspecified" || p.Country == "" || p.Currency == "" {
			continue
		}
		k := CellKey{Function: p.Function, Level: p.Level, Country: p.Country, Currency: p.Currency}
		a := groups[k]
		if a == nil {
			a = &acc{from: p.FirstSeen, to: p.FirstSeen}
			groups[k] = a
		}
		a.vals = append(a.vals, v)
		if p.FirstSeen.Before(a.from) {
			a.from = p.FirstSeen
		}
		if p.FirstSeen.After(a.to) {
			a.to = p.FirstSeen
		}
	}
	var out []Cell
	for k, a := range groups {
		if len(a.vals) < minSample {
			continue
		}
		slices.Sort(a.vals)
		n := len(a.vals)
		med := a.vals[n/2]
		if n%2 == 0 {
			med = a.vals[n/2-1] + (a.vals[n/2]-a.vals[n/2-1])/2
		}
		out = append(out, Cell{CellKey: k, MedianMinor: med, N: n, From: a.from, To: a.to})
	}
	slices.SortFunc(out, func(a, b Cell) int {
		return cmp.Or(cmp.Compare(a.Function, b.Function), cmp.Compare(a.Level, b.Level),
			cmp.Compare(a.Country, b.Country), cmp.Compare(a.Currency, b.Currency))
	})
	return out
}

func Find(cells []Cell, function, level, country string) (Cell, bool) {
	var best Cell
	found := false
	for _, c := range cells {
		if c.Function == function && c.Level == level && c.Country == country && (!found || c.N > best.N) {
			best, found = c, true
		}
	}
	return best, found
}
