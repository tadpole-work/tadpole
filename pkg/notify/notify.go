package notify

import (
	"context"
	"log/slog"
	"tadpole.work/tadpole/pkg/store"
	"time"
)

type Action string

const (
	ActionSave     Action = "save"
	ActionNotForMe Action = "not_for_me"
	ActionApplied  Action = "applied"
)

var Actions = []Action{ActionSave, ActionNotForMe, ActionApplied}

func (a Action) Valid() bool {
	for _, known := range Actions {
		if a == known {
			return true
		}
	}
	return false
}

type Item struct {
	JobID     string
	Title     string
	Company   string
	Locations []string
	ApplyURL  string
	RoleType  string
	ClosesAt  *time.Time
	Score     float64
	Reasons   []string
	Seniority string
	WorkMode  string
	Salary    *store.Salary
	FirstSeen time.Time
	Also      []string
	Features  map[string]float64
}

type Digest struct {
	Recipient   string
	Date        time.Time
	New         []Item
	ClosingSoon []Item
	Remaining   int
}

func (d Digest) Items() []Item {
	return append(append([]Item{}, d.New...), d.ClosingSoon...)
}

type Press struct {
	Recipient string
	JobID     string
	Action    Action
	At        time.Time
}

type Notifier interface {
	Send(ctx context.Context, d Digest) error
}

type Log struct {
	Logger *slog.Logger
}

func (l Log) Send(ctx context.Context, d Digest) error {
	logger := l.Logger
	if logger == nil {
		logger = slog.Default()
	}
	logger.InfoContext(ctx, "digest", "recipient", d.Recipient, "date", d.Date.Format(time.DateOnly),
		"new", len(d.New), "closingSoon", len(d.ClosingSoon), "remaining", d.Remaining)
	for _, item := range d.Items() {
		logger.InfoContext(ctx, "digest item", "recipient", d.Recipient, "job", item.JobID, "title", item.Title,
			"company", item.Company, "score", item.Score)
	}
	return nil
}
