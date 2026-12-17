package insights

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"
)

type Querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

type DateSource string

const (
	FirstSeen DateSource = "first_seen"
	Posted    DateSource = "posted"
)

type LoadOptions struct {
	CompanyIDs []string
	Date       DateSource
}

func LoadProgrammes(ctx context.Context, q Querier, o LoadOptions) ([]Programme, error) {
	dateCol := "j.first_seen_at"
	if o.Date == Posted {
		dateCol = "j.posted_at"
	}
	filter, args := companyFilter("j.company_id", o.CompanyIDs)
	rows, err := q.QueryContext(ctx, `SELECT j.company_id, c.name, j.title, j.opportunity_type, `+dateCol+`, j.status
		FROM jobs j JOIN companies c ON c.id = j.company_id
		WHERE j.opportunity_type <> 'not_early_careers' AND j.duplicate_of IS NULL AND `+dateCol+` IS NOT NULL`+filter, args...)
	if err != nil {
		return nil, err
	}
	var postings []Posting
	for rows.Next() {
		var p Posting
		var at int64
		var status string
		if err := rows.Scan(&p.CompanyID, &p.Company, &p.Title, &p.OpportunityType, &at, &status); err != nil {
			rows.Close()
			return nil, err
		}
		p.FirstSeen, p.Open = time.UnixMilli(at).UTC(), status == "open"
		postings = append(postings, p)
	}
	if err := finish(rows); err != nil {
		return nil, err
	}
	if o.Date == Posted {
		return Programmes(postings, nil), nil
	}
	tracked, err := trackedSince(ctx, q, o.CompanyIDs)
	if err != nil {
		return nil, err
	}
	return Programmes(postings, tracked), nil
}

func trackedSince(ctx context.Context, q Querier, companyIDs []string) (map[string]time.Time, error) {
	filter, args := companyFilter("company_id", companyIDs)
	where := ""
	if filter != "" {
		where = " WHERE " + strings.TrimPrefix(filter, " AND ")
	}
	rows, err := q.QueryContext(ctx, `SELECT company_id, MIN(first_seen_at) FROM jobs`+where+` GROUP BY company_id`, args...)
	if err != nil {
		return nil, err
	}
	out := map[string]time.Time{}
	for rows.Next() {
		var id string
		var at int64
		if err := rows.Scan(&id, &at); err != nil {
			rows.Close()
			return nil, err
		}
		out[id] = time.UnixMilli(at).UTC()
	}
	return out, finish(rows)
}

func LoadSalaryPostings(ctx context.Context, q Querier, since time.Time) ([]SalaryPosting, error) {
	rows, err := q.QueryContext(ctx, `SELECT COALESCE(j.function, ''), COALESCE(j.level, ''), j.country_codes,
			j.salary_currency, j.salary_period, j.salary_min_minor, COALESCE(j.salary_max_minor, 0), j.first_seen_at
		FROM jobs j
		WHERE j.salary_min_minor IS NOT NULL AND j.salary_currency IS NOT NULL AND j.salary_period IS NOT NULL
			AND j.duplicate_of IS NULL AND j.first_seen_at >= ?`, since.UnixMilli())
	if err != nil {
		return nil, err
	}
	var out []SalaryPosting
	for rows.Next() {
		var p SalaryPosting
		var countries string
		var at int64
		if err := rows.Scan(&p.Function, &p.Level, &countries, &p.Currency, &p.Period, &p.MinMinor, &p.MaxMinor, &at); err != nil {
			rows.Close()
			return nil, err
		}
		var codes []string
		if json.Unmarshal([]byte(countries), &codes) != nil || len(codes) != 1 {
			continue
		}
		p.Country, p.FirstSeen = codes[0], time.UnixMilli(at).UTC()
		out = append(out, p)
	}
	return out, finish(rows)
}

func companyFilter(col string, ids []string) (string, []any) {
	if len(ids) == 0 {
		return "", nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	return " AND " + col + " IN (?" + strings.Repeat(", ?", len(ids)-1) + ")", args
}

func finish(rows *sql.Rows) error {
	err := rows.Err()
	if cerr := rows.Close(); err == nil {
		err = cerr
	}
	return err
}
