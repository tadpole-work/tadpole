package insights

import (
	"cmp"
	"slices"
	"time"
)

type Case struct {
	Key       string        `json:"key"`
	Company   string        `json:"company"`
	Title     string        `json:"title"`
	Predicted time.Time     `json:"predicted"`
	Actual    time.Time     `json:"actual"`
	Error     time.Duration `json:"error"`
	Basis     int           `json:"basis"`
}

type BacktestResult struct {
	Programmes  int           `json:"programmes"`
	Cases       int           `json:"cases"`
	Within      int           `json:"within"`
	Share       float64       `json:"share"`
	MedianError time.Duration `json:"medianError"`
	Details     []Case        `json:"details"`
}

func Backtest(programmes []Programme) BacktestResult {
	var r BacktestResult
	var errs []time.Duration
	for _, p := range programmes {
		counted := false
		for i := 1; i < len(p.Openings); i++ {
			actual := p.Openings[i]
			if actual.Censored {
				continue
			}
			at, basis, ok := next(p.Openings[:i])
			if !ok {
				continue
			}
			at = alignTo(at, actual.At)
			e := at.Sub(actual.At)
			if e < 0 {
				e = -e
			}
			counted = true
			r.Cases++
			if e <= Tolerance {
				r.Within++
			}
			errs = append(errs, e)
			r.Details = append(r.Details, Case{Key: p.Key, Company: p.Company, Title: p.Title,
				Predicted: at, Actual: actual.At, Error: e, Basis: basis})
		}
		if counted {
			r.Programmes++
		}
	}
	if r.Cases > 0 {
		r.Share = float64(r.Within) / float64(r.Cases)
		r.MedianError = median(errs)
	}
	slices.SortFunc(r.Details, func(a, b Case) int { return cmp.Compare(b.Error, a.Error) })
	return r
}
