package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/bits"
	"strings"

	"tadpole.work/tadpole/pkg/normalize"
)

const (
	closeAfterMissedCrawls  = 3
	maxDuplicateSimhashBits = 3
)

type CrawlOutcome struct {
	RunID             string
	CompanyID         string
	Status            string
	HTTPStatus        int
	ETag              string
	DurationMs        int64
	Error             string
	RawPath           string
	ListedExternalIDs []string
	Jobs              []normalize.Job
}

type IngestStats struct {
	New, Updated, Closed int
}

type knownJob struct {
	rowHash     string
	status      string
	duplicateOf sql.NullString
}

const upsertJobSQL = `INSERT INTO jobs (
		id, company_id, external_id, title, description_md, apply_url, place_ids, locations_raw, country_codes,
		work_mode, opportunity_type, opportunity_confidence, seniority, salary_min_minor, salary_max_minor,
		salary_currency, salary_period, posted_at, closes_at, rolling, dedup_key, content_hash, row_hash, simhash,
		raw_path, first_seen_at, last_seen_at, updated_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), ?, ?, ?)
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
		raw_path = COALESCE(excluded.raw_path, jobs.raw_path),
		status = 'open',
		closed_at = NULL,
		missed_crawls = 0,
		last_seen_at = excluded.last_seen_at,
		updated_at = excluded.updated_at,
		role_type = NULL
	RETURNING rowid, first_seen_at`

type ingestStatements struct {
	upsert, ftsDelete, ftsInsert, candidates, setDuplicate, change *sql.Stmt
}

func prepareIngest(ctx context.Context, tx *sql.Tx) (*ingestStatements, error) {
	var s ingestStatements
	var errs []error
	prepare := func(dst **sql.Stmt, query string) {
		stmt, err := tx.PrepareContext(ctx, query)
		*dst = stmt
		errs = append(errs, err)
	}
	prepare(&s.upsert, upsertJobSQL)
	prepare(&s.ftsDelete, `DELETE FROM jobs_fts WHERE rowid = ?`)
	prepare(&s.ftsInsert, `INSERT INTO jobs_fts (rowid, title, company, locations, description) VALUES (?, ?, ?, ?, ?)`)
	prepare(&s.candidates, `SELECT id, simhash FROM jobs
		WHERE company_id = ? AND id <> ? AND status = 'open' AND duplicate_of IS NULL
			AND first_seen_at <= ? AND dedup_key = ?
		ORDER BY first_seen_at, id`)
	prepare(&s.setDuplicate, `UPDATE jobs SET duplicate_of = ? WHERE id = ?`)
	prepare(&s.change, `INSERT INTO job_changes (job_id, op, observed_at) VALUES (?, ?, ?)`)
	return &s, errors.Join(errs...)
}

func (s *ingestStatements) close() {
	for _, stmt := range []*sql.Stmt{s.upsert, s.ftsDelete, s.ftsInsert, s.candidates, s.setDuplicate, s.change} {
		if stmt != nil {
			stmt.Close()
		}
	}
}

func (s *Store) RecordCrawl(ctx context.Context, o CrawlOutcome) (IngestStats, error) {
	var stats IngestStats
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		now := unixMilli(s.now())
		if _, err := tx.ExecContext(ctx, `INSERT INTO crawl_results
				(crawl_run_id, company_id, status, http_status, jobs_seen, duration_ms, error, raw_path)
			VALUES (?, ?, ?, NULLIF(?, 0), ?, ?, NULLIF(?, ''), NULLIF(?, ''))`,
			o.RunID, o.CompanyID, o.Status, o.HTTPStatus, len(o.ListedExternalIDs), o.DurationMs, o.Error, o.RawPath); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE companies SET
				last_crawled_at = ?,
				last_status = ?,
				etag = COALESCE(NULLIF(?, ''), etag),
				consecutive_failures = CASE WHEN ? IN ('ok', 'not_modified') THEN 0 ELSE consecutive_failures + 1 END,
				lease_until = NULL,
				lease_owner = NULL
			WHERE id = ?`, now, o.Status, o.ETag, o.Status, o.CompanyID); err != nil {
			return err
		}
		switch o.Status {
		case "not_modified":
			_, err := tx.ExecContext(ctx, `UPDATE jobs SET last_seen_at = ? WHERE company_id = ? AND status = 'open'`,
				now, o.CompanyID)
			return err
		case "ok":
			var err error
			stats, err = ingest(ctx, tx, o, now, s.recordChanges)
			return err
		}
		return nil
	})
	return stats, err
}

func ingest(ctx context.Context, tx *sql.Tx, o CrawlOutcome, now int64, recordChanges bool) (IngestStats, error) {
	var stats IngestStats
	known, err := knownJobs(ctx, tx, o.CompanyID)
	if err != nil {
		return stats, err
	}
	var companyName string
	if err := tx.QueryRowContext(ctx, `SELECT name FROM companies WHERE id = ?`, o.CompanyID).Scan(&companyName); err != nil {
		return stats, err
	}
	stmts, err := prepareIngest(ctx, tx)
	defer stmts.close()
	if err != nil {
		return stats, err
	}

	var unchanged []string
	for _, j := range o.Jobs {
		hash := rowHash(j)
		old, seenBefore := known[j.ExternalID]
		if seenBefore && old.rowHash == hash && old.status == "open" {
			unchanged = append(unchanged, j.ExternalID)
			continue
		}
		if seenBefore {
			stats.Updated++
		} else {
			stats.New++
		}
		id := JobID(o.CompanyID, j.ExternalID)
		var rowID, firstSeen int64
		if err := stmts.upsert.QueryRowContext(ctx, upsertArgs(id, o, j, hash, now)...).Scan(&rowID, &firstSeen); err != nil {
			return stats, err
		}
		if _, err := stmts.ftsDelete.ExecContext(ctx, rowID); err != nil {
			return stats, err
		}
		if _, err := stmts.ftsInsert.ExecContext(ctx, rowID, j.Title, companyName, strings.Join(j.LocationsRaw, " "), j.DescriptionMD); err != nil {
			return stats, err
		}
		canonical, err := findCanonical(ctx, stmts.candidates, o.CompanyID, id, firstSeen, j)
		if err != nil {
			return stats, err
		}
		if canonical.Valid || old.duplicateOf.Valid {
			if _, err := stmts.setDuplicate.ExecContext(ctx, canonical, id); err != nil {
				return stats, err
			}
		}
		if recordChanges {
			if _, err := stmts.change.ExecContext(ctx, id, "upsert", now); err != nil {
				return stats, err
			}
		}
	}

	if err := markSeen(ctx, tx, o.CompanyID, unchanged, now); err != nil {
		return stats, err
	}
	listed, err := json.Marshal(nonNil(o.ListedExternalIDs))
	if err != nil {
		return stats, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE jobs SET missed_crawls = missed_crawls + 1
		WHERE company_id = ? AND status = 'open' AND external_id NOT IN (SELECT value FROM json_each(?))`,
		o.CompanyID, string(listed)); err != nil {
		return stats, err
	}
	closed, err := closeMissing(ctx, tx, o.CompanyID, now)
	if err != nil {
		return stats, err
	}
	stats.Closed = len(closed)
	if recordChanges {
		for _, id := range closed {
			if _, err := stmts.change.ExecContext(ctx, id, "close", now); err != nil {
				return stats, err
			}
		}
	}
	if len(closed) > 0 {
		closedIDs, err := json.Marshal(closed)
		if err != nil {
			return stats, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE jobs SET duplicate_of = NULL
			WHERE duplicate_of IN (SELECT value FROM json_each(?)) AND status = 'open'`, string(closedIDs)); err != nil {
			return stats, err
		}
	}
	return stats, tagUntagged(ctx, tx)
}

func rowHash(j normalize.Job) string {
	encoded, _ := json.Marshal(j)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:16])
}

func markSeen(ctx context.Context, tx *sql.Tx, companyID string, externalIDs []string, now int64) error {
	if len(externalIDs) == 0 {
		return nil
	}
	encoded, err := json.Marshal(externalIDs)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE jobs SET last_seen_at = ?, missed_crawls = 0
		WHERE company_id = ? AND external_id IN (SELECT value FROM json_each(?))`, now, companyID, string(encoded))
	return err
}

func knownJobs(ctx context.Context, tx *sql.Tx, companyID string) (map[string]knownJob, error) {
	rows, err := tx.QueryContext(ctx, `SELECT external_id, row_hash, status, duplicate_of FROM jobs WHERE company_id = ?`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	known := map[string]knownJob{}
	for rows.Next() {
		var k knownJob
		var ext string
		if err := rows.Scan(&ext, &k.rowHash, &k.status, &k.duplicateOf); err != nil {
			return nil, err
		}
		known[ext] = k
	}
	return known, rows.Err()
}

func upsertArgs(id string, o CrawlOutcome, j normalize.Job, hash string, now int64) []any {
	placeIDs, _ := json.Marshal(nonNil(j.PlaceIDs))
	locations, _ := json.Marshal(nonNil(j.LocationsRaw))
	countries, _ := json.Marshal(nonNil(j.CountryCodes))
	var salaryMin, salaryMax sql.NullInt64
	var currency, period sql.NullString
	if s := j.Salary; s != nil {
		salaryMin = sql.NullInt64{Int64: s.MinMinor, Valid: true}
		salaryMax = sql.NullInt64{Int64: s.MaxMinor, Valid: true}
		currency = sql.NullString{String: s.Currency, Valid: true}
		period = sql.NullString{String: s.Period, Valid: true}
	}
	return []any{
		id, o.CompanyID, j.ExternalID, j.Title, j.DescriptionMD, j.ApplyURL, string(placeIDs), string(locations),
		string(countries), j.WorkMode, j.RuleType, j.RuleTypeConfidence, j.Seniority, salaryMin, salaryMax,
		currency, period, optionalUnixMilli(j.PostedAt), optionalUnixMilli(j.ClosesAt), j.Rolling, j.DedupKey,
		j.ContentHash, hash, j.SimHash, o.RawPath, now, now, now,
	}
}

func findCanonical(ctx context.Context, candidates *sql.Stmt, companyID, id string, firstSeen int64, j normalize.Job) (sql.NullString, error) {
	rows, err := candidates.QueryContext(ctx, companyID, id, firstSeen, j.DedupKey)
	if err != nil {
		return sql.NullString{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var candidate string
		var simhash int64
		if err := rows.Scan(&candidate, &simhash); err != nil {
			return sql.NullString{}, err
		}
		if bits.OnesCount64(uint64(simhash^j.SimHash)) <= maxDuplicateSimhashBits {
			return sql.NullString{String: candidate, Valid: true}, nil
		}
	}
	return sql.NullString{}, rows.Err()
}

func closeMissing(ctx context.Context, tx *sql.Tx, companyID string, now int64) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `UPDATE jobs SET status = 'closed', closed_at = ?
		WHERE company_id = ? AND status = 'open' AND missed_crawls >= ?
		RETURNING id`, now, companyID, closeAfterMissedCrawls)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var closed []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		closed = append(closed, id)
	}
	return closed, rows.Err()
}
