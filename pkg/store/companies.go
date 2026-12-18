package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

const (
	OriginCurated   = "curated"
	OriginUser      = "user"
	OriginHarvested = "harvested"
)

type Seed struct {
	Name       string
	Origin     string
	ATS        string
	BoardSlug  string
	CareersURL string
	Domain     string
	Sectors    []string
}

type Company struct {
	ID                  string     `json:"id"`
	Name                string     `json:"name"`
	ATS                 string     `json:"ats"`
	BoardSlug           string     `json:"boardSlug"`
	Enabled             bool       `json:"enabled"`
	LastCrawledAt       *time.Time `json:"lastCrawledAt,omitempty"`
	LastStatus          string     `json:"lastStatus,omitempty"`
	ConsecutiveFailures int        `json:"consecutiveFailures"`
	OpenJobs            int        `json:"openJobs"`
}

type Claimed struct {
	ID        string
	ATS       string
	BoardSlug string
	ETag      string
}

type ClaimParams struct {
	Owner   string
	MinAge  time.Duration
	Lease   time.Duration
	OnlyIDs []string
	Limit   int
}

func (s *Store) AddCompanies(ctx context.Context, seeds []Seed) (int, error) {
	added := 0
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		now := unixMilli(s.now())
		for _, seed := range seeds {
			sectors, err := json.Marshal(nonNil(seed.Sectors))
			if err != nil {
				return err
			}
			origin, listed := seed.Origin, 1
			if origin == "" {
				origin = OriginCurated
			}
			if origin == OriginHarvested {
				listed = 0
			}
			res, err := tx.ExecContext(ctx, `INSERT INTO companies (id, name, ats_type, board_slug, careers_url, sectors, domain, origin, listed, created_at)
				VALUES (?, ?, ?, ?, NULLIF(?, ''), ?, NULLIF(?, ''), ?, ?, ?)
				ON CONFLICT (ats_type, board_slug) DO NOTHING`,
				CompanyID(seed.ATS, seed.BoardSlug), seed.Name, seed.ATS, seed.BoardSlug, seed.CareersURL,
				string(sectors), seed.Domain, origin, listed, now)
			if err != nil {
				return err
			}
			n, err := res.RowsAffected()
			if err != nil {
				return err
			}
			added += int(n)
		}
		return nil
	})
	return added, err
}

func (s *Store) ListCompanies(ctx context.Context) ([]Company, error) {
	rows, err := s.read.QueryContext(ctx, `SELECT c.id, c.name, c.ats_type, c.board_slug, c.enabled, c.last_crawled_at,
			COALESCE(c.last_status, ''), c.consecutive_failures,
			(SELECT count(*) FROM jobs j WHERE j.company_id = c.id AND j.status = 'open' AND j.duplicate_of IS NULL)
		FROM companies c ORDER BY c.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Company
	for rows.Next() {
		var c Company
		var lastCrawled sql.NullInt64
		if err := rows.Scan(&c.ID, &c.Name, &c.ATS, &c.BoardSlug, &c.Enabled, &lastCrawled, &c.LastStatus,
			&c.ConsecutiveFailures, &c.OpenJobs); err != nil {
			return nil, err
		}
		c.LastCrawledAt = timeFromMilli(lastCrawled)
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) ClaimDue(ctx context.Context, p ClaimParams) ([]Claimed, error) {
	only, err := json.Marshal(nonNil(p.OnlyIDs))
	if err != nil {
		return nil, err
	}
	now := s.now()
	var out []Claimed
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `UPDATE companies SET lease_until = ?, lease_owner = ?
			WHERE id IN (
				SELECT id FROM companies
				WHERE enabled = 1
					AND (lease_until IS NULL OR lease_until < ?)
					AND (last_crawled_at IS NULL OR last_crawled_at <= ?)
					AND (? = '[]' OR id IN (`+jsonValues(s.pg, "?")+`))
				ORDER BY last_crawled_at IS NOT NULL, last_crawled_at
				LIMIT ?
			)
			RETURNING id, ats_type, board_slug, COALESCE(etag, '')`,
			unixMilli(now.Add(p.Lease)), p.Owner, unixMilli(now), unixMilli(now.Add(-p.MinAge)),
			string(only), string(only), p.Limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c Claimed
			if err := rows.Scan(&c.ID, &c.ATS, &c.BoardSlug, &c.ETag); err != nil {
				return err
			}
			out = append(out, c)
		}
		return rows.Err()
	})
	return out, err
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
