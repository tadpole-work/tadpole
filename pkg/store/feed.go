package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

var ErrCursorExpired = errors.New("feed cursor is older than the changelog; download a snapshot")

type FeedCompany struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	ATS       string   `json:"ats"`
	BoardSlug string   `json:"boardSlug"`
	Sectors   []string `json:"sectors"`
}

type FeedJob struct {
	ID             string      `json:"id"`
	Company        FeedCompany `json:"company"`
	ExternalID     string      `json:"externalId"`
	Title          string      `json:"title"`
	DescriptionMD  string      `json:"descriptionMarkdown"`
	ApplyURL       string      `json:"applyUrl"`
	PlaceIDs       []string    `json:"placeIds"`
	LocationsRaw   []string    `json:"locations"`
	CountryCodes   []string    `json:"countryCodes"`
	WorkMode       string      `json:"workMode"`
	Type           string      `json:"type"`
	TypeConfidence float64     `json:"typeConfidence"`
	Seniority      string      `json:"seniority"`
	Salary         *Salary     `json:"salary,omitempty"`
	PostedAt       *time.Time  `json:"postedAt,omitempty"`
	ClosesAt       *time.Time  `json:"closesAt,omitempty"`
	Rolling        bool        `json:"rolling"`
	DedupKey       string      `json:"dedupKey"`
	ContentHash    string      `json:"contentHash"`
	RowHash        string      `json:"rowHash"`
	SimHash        int64       `json:"simhash"`
	FirstSeenAt    time.Time   `json:"firstSeenAt"`
	ObservedAt     time.Time   `json:"observedAt"`
	VectorModel    string      `json:"vectorModel,omitempty"`
	Vector         []byte      `json:"vector,omitempty"`
}

type FeedRecord struct {
	Op         string    `json:"op"`
	JobID      string    `json:"jobId"`
	ObservedAt time.Time `json:"observedAt"`
	Job        *FeedJob  `json:"job,omitempty"`
}

type FeedPage struct {
	From    int64
	To      int64
	More    bool
	Records []FeedRecord
}

const feedJobColumns = `j.id, c.id, c.name, c.ats_type, c.board_slug, c.sectors, j.external_id, j.title, j.description_md,
	j.apply_url, j.place_ids, j.locations_raw, j.country_codes, j.work_mode, j.opportunity_type, j.opportunity_confidence,
	j.seniority, j.salary_min_minor, j.salary_max_minor, j.salary_currency, j.salary_period, j.posted_at, j.closes_at,
	j.rolling, j.dedup_key, j.content_hash, j.row_hash, j.simhash, j.first_seen_at, j.updated_at, j.status,
	j.duplicate_of IS NOT NULL, COALESCE(v.model, ''), v.vec`

const feedJobJoins = ` FROM jobs j JOIN companies c ON c.id = j.company_id LEFT JOIN job_vectors v ON v.job_id = j.id`

type feedRow struct {
	job       FeedJob
	status    string
	duplicate bool
}

func scanFeedJob(row interface{ Scan(...any) error }) (feedRow, error) {
	var r feedRow
	j := &r.job
	var sectors, places, locations, countries string
	var salaryMin, salaryMax, posted, closes sql.NullInt64
	var currency, period sql.NullString
	var firstSeen, updated int64
	if err := row.Scan(&j.ID, &j.Company.ID, &j.Company.Name, &j.Company.ATS, &j.Company.BoardSlug, &sectors, &j.ExternalID,
		&j.Title, &j.DescriptionMD, &j.ApplyURL, &places, &locations, &countries, &j.WorkMode, &j.Type, &j.TypeConfidence,
		&j.Seniority, &salaryMin, &salaryMax, &currency, &period, &posted, &closes, &j.Rolling, &j.DedupKey, &j.ContentHash,
		&j.RowHash, &j.SimHash, &firstSeen, &updated, &r.status, &r.duplicate, &j.VectorModel, &j.Vector); err != nil {
		return r, err
	}
	for dst, src := range map[*[]string]string{&j.Company.Sectors: sectors, &j.PlaceIDs: places, &j.LocationsRaw: locations, &j.CountryCodes: countries} {
		if err := json.Unmarshal([]byte(src), dst); err != nil {
			return r, err
		}
	}
	if salaryMin.Valid && currency.Valid {
		j.Salary = &Salary{MinMinor: salaryMin.Int64, MaxMinor: salaryMax.Int64, Currency: currency.String, Period: period.String}
	}
	j.PostedAt, j.ClosesAt = timeFromMilli(posted), timeFromMilli(closes)
	j.FirstSeenAt, j.ObservedAt = time.UnixMilli(firstSeen).UTC(), time.UnixMilli(updated).UTC()
	return r, nil
}

func (s *Store) Changes(ctx context.Context, since int64, limit int) (FeedPage, error) {
	page := FeedPage{From: since, To: since}
	tx, err := s.read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return page, err
	}
	defer tx.Rollback()
	var minSeq sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT min(seq) FROM job_changes`).Scan(&minSeq); err != nil {
		return page, err
	}
	if minSeq.Valid && since < minSeq.Int64-1 && since > 0 {
		return page, ErrCursorExpired
	}
	rows, err := tx.QueryContext(ctx, `SELECT seq, job_id, op, observed_at FROM job_changes WHERE seq > ? ORDER BY seq LIMIT ?`, since, limit+1)
	if err != nil {
		return page, err
	}
	type change struct {
		seq      int64
		jobID    string
		op       string
		observed int64
	}
	var changes []change
	for rows.Next() {
		var c change
		if err := rows.Scan(&c.seq, &c.jobID, &c.op, &c.observed); err != nil {
			rows.Close()
			return page, err
		}
		changes = append(changes, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return page, err
	}
	if len(changes) > limit {
		changes, page.More = changes[:limit], true
	}
	latest := map[string]int{}
	var order []string
	for i, c := range changes {
		if _, ok := latest[c.jobID]; !ok {
			order = append(order, c.jobID)
		}
		latest[c.jobID] = i
		page.To = c.seq
	}
	for _, id := range order {
		c := changes[latest[id]]
		rec := FeedRecord{Op: c.op, JobID: id, ObservedAt: time.UnixMilli(c.observed).UTC()}
		if c.op == "upsert" {
			r, err := scanFeedJob(tx.QueryRowContext(ctx, `SELECT `+feedJobColumns+feedJobJoins+` WHERE j.id = ?`, id))
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return page, err
			}
			if r.status != "open" || r.duplicate {
				rec.Op = "close"
			} else {
				rec.Job = &r.job
			}
		}
		page.Records = append(page.Records, rec)
	}
	return page, nil
}

func (s *Store) Snapshot(ctx context.Context, header func(to int64) error, emit func(FeedJob) error) error {
	tx, err := s.read.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var to sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT max(seq) FROM job_changes`).Scan(&to); err != nil {
		return err
	}
	if err := header(to.Int64); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT `+feedJobColumns+feedJobJoins+` WHERE j.status = 'open' AND j.duplicate_of IS NULL`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		r, err := scanFeedJob(rows)
		if err != nil {
			return err
		}
		if err := emit(r.job); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (s *Store) CompactChanges(ctx context.Context, keep time.Duration) (int64, error) {
	cutoff := unixMilli(s.now().Add(-keep))
	res, err := s.write.ExecContext(ctx, `DELETE FROM job_changes WHERE observed_at < ? AND seq < (SELECT max(seq) FROM job_changes)`, cutoff)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *Store) Setting(ctx context.Context, key string) (string, error) {
	var v string
	err := s.read.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	_, err := s.write.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

const FeedCursorSetting = "feed_cursor"

type ApplyStats struct {
	Upserted, Closed, Skipped int
}

func (s *Store) ApplyFeed(ctx context.Context, records []FeedRecord, cursor int64) (ApplyStats, error) {
	var stats ApplyStats
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		upsert, err := tx.PrepareContext(ctx, s.feedUpsertSQL())
		if err != nil {
			return err
		}
		defer upsert.Close()
		for _, r := range records {
			switch r.Op {
			case "upsert":
				if r.Job == nil {
					continue
				}
				applied, err := applyFeedJob(ctx, tx, upsert, *r.Job)
				if err != nil {
					return err
				}
				if applied {
					stats.Upserted++
				} else {
					stats.Skipped++
				}
			case "close":
				res, err := tx.ExecContext(ctx, `UPDATE jobs SET status = 'closed', closed_at = ?, updated_at = ?
					WHERE id = ? AND status = 'open' AND last_seen_at <= ?`,
					unixMilli(r.ObservedAt), unixMilli(r.ObservedAt), r.JobID, unixMilli(r.ObservedAt))
				if err != nil {
					return err
				}
				if n, _ := res.RowsAffected(); n > 0 {
					stats.Closed++
				}
			}
		}
		if err := tagUntagged(ctx, tx); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)
			ON CONFLICT (key) DO UPDATE SET value = excluded.value`, FeedCursorSetting, jsonInt(cursor))
		return err
	})
	return stats, err
}

func jsonInt(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func (s *Store) feedUpsertSQL() string {
	if s.pg {
		return strings.NewReplacer("min(jobs.first_seen_at", "LEAST(jobs.first_seen_at", "max(jobs.last_seen_at", "GREATEST(jobs.last_seen_at").Replace(feedUpsertSQL)
	}
	return feedUpsertSQL
}

const feedUpsertSQL = `INSERT INTO jobs (
		id, company_id, external_id, title, description_md, apply_url, place_ids, locations_raw, country_codes,
		work_mode, opportunity_type, opportunity_confidence, seniority, salary_min_minor, salary_max_minor,
		salary_currency, salary_period, posted_at, closes_at, rolling, dedup_key, content_hash, row_hash, simhash,
		first_seen_at, last_seen_at, updated_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT (company_id, external_id) DO UPDATE SET
		title = excluded.title,
		description_md = excluded.description_md,
		apply_url = excluded.apply_url,
		place_ids = excluded.place_ids,
		locations_raw = excluded.locations_raw,
		country_codes = excluded.country_codes,
		work_mode = excluded.work_mode,
		opportunity_type = excluded.opportunity_type,
		opportunity_confidence = excluded.opportunity_confidence,
		seniority = excluded.seniority,
		salary_min_minor = excluded.salary_min_minor,
		salary_max_minor = excluded.salary_max_minor,
		salary_currency = excluded.salary_currency,
		salary_period = excluded.salary_period,
		posted_at = COALESCE(excluded.posted_at, jobs.posted_at),
		closes_at = excluded.closes_at,
		rolling = excluded.rolling,
		dedup_key = excluded.dedup_key,
		content_hash = excluded.content_hash,
		row_hash = excluded.row_hash,
		simhash = excluded.simhash,
		first_seen_at = min(jobs.first_seen_at, excluded.first_seen_at),
		last_seen_at = max(jobs.last_seen_at, excluded.last_seen_at),
		status = 'open',
		closed_at = NULL,
		missed_crawls = 0,
		updated_at = excluded.updated_at,
		role_type = NULL
	WHERE excluded.updated_at >= jobs.updated_at
	RETURNING rowid`

func applyFeedJob(ctx context.Context, tx *sql.Tx, upsert *sql.Stmt, j FeedJob) (bool, error) {
	sectors, _ := json.Marshal(nonNil(j.Company.Sectors))
	if _, err := tx.ExecContext(ctx, `INSERT INTO companies (id, name, ats_type, board_slug, sectors, created_at)
		VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`, j.Company.ID, j.Company.Name, j.Company.ATS, j.Company.BoardSlug,
		string(sectors), unixMilli(j.ObservedAt)); err != nil {
		return false, err
	}
	places, _ := json.Marshal(nonNil(j.PlaceIDs))
	locations, _ := json.Marshal(nonNil(j.LocationsRaw))
	countries, _ := json.Marshal(nonNil(j.CountryCodes))
	var salaryMin, salaryMax sql.NullInt64
	var currency, period sql.NullString
	if j.Salary != nil {
		salaryMin = sql.NullInt64{Int64: j.Salary.MinMinor, Valid: true}
		salaryMax = sql.NullInt64{Int64: j.Salary.MaxMinor, Valid: true}
		currency = sql.NullString{String: j.Salary.Currency, Valid: true}
		period = sql.NullString{String: j.Salary.Period, Valid: true}
	}
	observed := unixMilli(j.ObservedAt)
	var rowID int64
	err := upsert.QueryRowContext(ctx, j.ID, j.Company.ID, j.ExternalID, j.Title, j.DescriptionMD, j.ApplyURL, string(places),
		string(locations), string(countries), j.WorkMode, j.Type, j.TypeConfidence, j.Seniority, salaryMin, salaryMax,
		currency, period, optionalUnixMilli(j.PostedAt), optionalUnixMilli(j.ClosesAt), j.Rolling, j.DedupKey,
		j.ContentHash, j.RowHash, j.SimHash, unixMilli(j.FirstSeenAt), observed, observed).Scan(&rowID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM jobs_fts WHERE rowid = ?`, rowID); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO jobs_fts (rowid, title, company, locations, description) VALUES (?, ?, ?, ?, ?)`,
		rowID, j.Title, j.Company.Name, strings.Join(j.LocationsRaw, " "), j.DescriptionMD); err != nil {
		return false, err
	}
	if len(j.Vector) > 0 && j.VectorModel != "" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO job_vectors (job_id, model, content_hash, vec) VALUES (?, ?, ?, ?)
			ON CONFLICT (job_id) DO UPDATE SET model = excluded.model, content_hash = excluded.content_hash, vec = excluded.vec`,
			j.ID, j.VectorModel, j.ContentHash, j.Vector); err != nil {
			return false, err
		}
	}
	return true, nil
}
