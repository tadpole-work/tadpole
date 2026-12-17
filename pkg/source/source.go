package source

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"tadpole.work/tadpole/pkg/fetch"
)

type Status string

const (
	StatusOK          Status = "ok"
	StatusNotModified Status = "not_modified"
	StatusNotFound    Status = "not_found"
	StatusError       Status = "error"
)

type RawJob struct {
	ExternalID    string
	Title         string
	Locations     []string
	WorkplaceHint string
	ApplyURL      string
	HTML          string
	PostedAt      *time.Time
	Deadline      *time.Time
	SalaryText    string
	Country       string
	Heuristic     bool
	ListedOnly    bool
}

type Result struct {
	Status     Status
	HTTPStatus int
	RetryAfter time.Duration
	ETag       string
	Raw        []byte
	Jobs       []RawJob
}

type Source interface {
	Host() string
	Fetch(ctx context.Context, slug, etag string) (Result, error)
}

type boardHoster interface {
	BoardHost(slug string) string
}

func BoardHost(src Source, slug string) string {
	if h, ok := src.(boardHoster); ok {
		return h.BoardHost(slug)
	}
	return src.Host()
}

type Counter interface {
	Count(ctx context.Context, slug string) (int, error)
}

var ErrUnsupported = errors.New("ats not supported yet")

type Registry map[string]Source

func (r Registry) Get(ats string) (Source, error) {
	s, ok := r[ats]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrUnsupported, ats)
	}
	return s, nil
}

func NewRegistry(c *fetch.Client, wait func(ctx context.Context, host string) error, wantDetail func(title, location string) bool) Registry {
	return NewRegistryWithWorkday(c, c, wait, wantDetail)
}

func NewRegistryWithWorkday(c, workdayClient *fetch.Client, wait func(ctx context.Context, host string) error, wantDetail func(title, location string) bool) Registry {
	return Registry{
		"greenhouse":      Greenhouse{Client: c, BaseURL: "https://boards-api.greenhouse.io"},
		"lever":           Lever{Client: c, BaseURL: "https://api.lever.co"},
		"ashby":           Ashby{Client: c, BaseURL: "https://api.ashbyhq.com"},
		"workday":         Workday{Client: workdayClient, Wait: wait, WantDetail: wantDetail},
		"workable":        Workable{Client: c, BaseURL: "https://apply.workable.com"},
		"smartrecruiters": SmartRecruiters{Client: c, BaseURL: "https://api.smartrecruiters.com", WantDetail: wantDetail},
		"teamtailor":      Teamtailor{Client: c},
		"recruitee":       Recruitee{Client: c},
		"personio":        Personio{Client: c},
		"icims":           ICIMS{Client: c, WantDetail: wantDetail},
		"successfactors":  SuccessFactors{Client: c, WantDetail: wantDetail},
		"oracle":          Oracle{Client: c, WantDetail: wantDetail},
		"eightfold":       Eightfold{Client: c, WantDetail: wantDetail},
		"oleeo":           Oleeo{Client: c, WantDetail: wantDetail},
		"phenom":          Phenom{Client: c, WantDetail: wantDetail},
		"avature":         Avature{Client: c, WantDetail: wantDetail},
		"apple":           Apple{Client: c, WantDetail: wantDetail},
		"amazon":          Amazon{Client: c},
	}
}

func hostOf(base string) string {
	u, err := url.Parse(base)
	if err != nil {
		return base
	}
	return u.Host
}

func get(ctx context.Context, c *fetch.Client, u, etag string, parse func([]byte) ([]RawJob, error)) (Result, error) {
	res, err := c.Get(ctx, u, etag)
	if err != nil {
		return Result{Status: StatusError}, err
	}
	out := Result{HTTPStatus: res.Status, ETag: res.ETag}
	switch res.Status {
	case http.StatusOK:
	case http.StatusNotModified:
		out.Status = StatusNotModified
		out.ETag = etag
		return out, nil
	case http.StatusNotFound:
		out.Status = StatusNotFound
		return out, nil
	default:
		out.Status = StatusError
		out.RetryAfter = res.RetryAfter
		return out, fmt.Errorf("unexpected HTTP %d", res.Status)
	}
	jobs, err := parse(res.Body)
	if err != nil {
		out.Status = StatusError
		return out, fmt.Errorf("parse: %w", err)
	}
	out.Status, out.Raw, out.Jobs = StatusOK, res.Body, jobs
	return out, nil
}

func decode[T any](b []byte) (T, error) {
	var v T
	err := json.Unmarshal(b, &v)
	return v, err
}

func parseTime(s string) *time.Time {
	if s == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return nil
	}
	return &t
}
