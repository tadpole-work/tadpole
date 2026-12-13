package ui

import (
	"fmt"
	"strings"
	"time"

	"tadpole.work/tadpole/internal/store"
)

var currencySymbols = map[string]string{"GBP": "£", "USD": "$", "EUR": "€"}

func compactAmount(minor int64) string {
	whole := minor / 100
	if whole >= 1000 && whole%1000 == 0 {
		return fmt.Sprintf("%dk", whole/1000)
	}
	if whole >= 1000 {
		return fmt.Sprintf("%.1fk", float64(whole)/1000)
	}
	return fmt.Sprintf("%d", whole)
}

func shortSalary(s *store.Salary) string {
	if s == nil {
		return "Not listed"
	}
	symbol, ok := currencySymbols[s.Currency]
	if !ok {
		symbol = s.Currency + " "
	}
	amount := symbol + compactAmount(s.MinMinor)
	if s.MaxMinor != s.MinMinor {
		amount += "–" + symbol + compactAmount(s.MaxMinor)
	}
	if s.Period != "" && s.Period != "year" {
		amount += " per " + s.Period
	}
	return amount
}

func age(t *time.Time) string {
	if t == nil {
		return "-"
	}
	days := int(time.Since(*t).Hours() / 24)
	switch {
	case days < 1:
		return "today"
	case days < 14:
		return fmt.Sprintf("%dd", days)
	case days < 60:
		return fmt.Sprintf("%dw", days/7)
	default:
		return t.Format("2 Jan 2006")
	}
}

func label(s string) string {
	if s == "" || s == "unspecified" {
		return "-"
	}
	s = strings.ReplaceAll(s, "_", " ")
	return strings.ToUpper(s[:1]) + s[1:]
}

type chip struct {
	Tone  string
	Label string
}

var outcomeChips = map[string]chip{
	"interviewing": {"interview", "Interviewing"},
	"offer":        {"offer", "Offer"},
	"rejected":     {"rejected", "Rejected"},
	"withdrawn":    {"draft", "Withdrawn"},
}

var stateChips = map[store.AppState]chip{
	store.Draft:            {"draft", "Draft"},
	store.AwaitingApproval: {"waiting", "Waiting for you"},
	store.Approved:         {"approved", "Approved"},
	store.Submitting:       {"approved", "Sending"},
	store.Submitted:        {"sent", "Sent"},
	store.NeedsHuman:       {"needs", "Needs you"},
	store.Failed:           {"rejected", "Failed"},
	store.Unknown:          {"unknown", "Unknown"},
	store.Discarded:        {"draft", "Discarded"},
	store.FormChanged:      {"needs", "Form changed"},
}

func statusChip(state store.AppState, outcome string) chip {
	if c, ok := outcomeChips[outcome]; ok {
		return c
	}
	if c, ok := stateChips[state]; ok {
		return c
	}
	return chip{"draft", label(string(state))}
}

func countLabel(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
