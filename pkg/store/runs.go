package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type RunTotals struct {
	ID          string
	Companies   int
	NotModified int
	Errors      int
	JobsNew     int
	JobsUpdated int
	JobsClosed  int
}

type Run struct {
	RunTotals
	Trigger    string
	StartedAt  time.Time
	FinishedAt *time.Time
	Done       int
}

const runColumns = `id, trigger, started_at, finished_at, companies, not_modified, errors, jobs_new, jobs_updated,
	jobs_closed, (SELECT count(*) FROM crawl_results r WHERE r.crawl_run_id = crawl_runs.id)`

func scanRun(row interface{ Scan(...any) error }) (Run, error) {
	var r Run
	var started int64
	var finished sql.NullInt64
	err := row.Scan(&r.ID, &r.Trigger, &started, &finished, &r.Companies, &r.NotModified, &r.Errors,
		&r.JobsNew, &r.JobsUpdated, &r.JobsClosed, &r.Done)
	r.StartedAt = time.UnixMilli(started).UTC()
	r.FinishedAt = timeFromMilli(finished)
	return r, err
}

func (s *Store) GetRun(ctx context.Context, id string) (Run, error) {
	r, err := scanRun(s.read.QueryRowContext(ctx, `SELECT `+runColumns+` FROM crawl_runs WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Run{}, ErrNotFound
	}
	return r, err
}

func (s *Store) RecentRuns(ctx context.Context, limit int) ([]Run, error) {
	rows, err := s.read.QueryContext(ctx, `SELECT `+runColumns+` FROM crawl_runs ORDER BY started_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Run
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) MarkRunClaimed(ctx context.Context, id string, companies int) error {
	_, err := s.write.ExecContext(ctx, `UPDATE crawl_runs SET companies = ? WHERE id = ?`, companies, id)
	return err
}

func (s *Store) CreateRun(ctx context.Context, id, trigger string) error {
	_, err := s.write.ExecContext(ctx, `INSERT INTO crawl_runs (id, trigger, started_at) VALUES (?, ?, ?)`,
		id, trigger, unixMilli(s.now()))
	return err
}

func (s *Store) FinishRun(ctx context.Context, t RunTotals) error {
	_, err := s.write.ExecContext(ctx, `UPDATE crawl_runs SET finished_at = ?, companies = ?, not_modified = ?,
			errors = ?, jobs_new = ?, jobs_updated = ?, jobs_closed = ?
		WHERE id = ?`,
		unixMilli(s.now()), t.Companies, t.NotModified, t.Errors, t.JobsNew, t.JobsUpdated, t.JobsClosed, t.ID)
	return err
}

func (s *Store) LastRun(ctx context.Context) (*Run, error) {
	runs, err := s.RecentRuns(ctx, 1)
	if err != nil || len(runs) == 0 {
		return nil, err
	}
	return &runs[0], nil
}

type Counts struct {
	Companies        int
	EnabledCompanies int
	OpenJobs         int
	ClosedJobs       int
}

func (s *Store) Counts(ctx context.Context) (Counts, error) {
	var c Counts
	err := s.read.QueryRowContext(ctx, `SELECT
			(SELECT count(*) FROM companies),
			(SELECT count(*) FROM companies WHERE enabled = 1),
			(SELECT count(*) FROM jobs WHERE status = 'open' AND duplicate_of IS NULL),
			(SELECT count(*) FROM jobs WHERE status = 'closed')`).
		Scan(&c.Companies, &c.EnabledCompanies, &c.OpenJobs, &c.ClosedJobs)
	return c, err
}

type Health struct {
	Freshness       float64
	LastFinishedAge time.Duration
	ChangelogRows   int
}

func (s *Store) Health(ctx context.Context, window time.Duration) (Health, error) {
	var h Health
	var fresh, enabled, changes int
	var lastFinished sql.NullInt64
	err := s.read.QueryRowContext(ctx, `SELECT
			(SELECT count(*) FROM companies WHERE enabled = 1 AND last_crawled_at >= ?),
			(SELECT count(*) FROM companies WHERE enabled = 1),
			(SELECT max(finished_at) FROM crawl_runs),
			(SELECT count(*) FROM job_changes)`, unixMilli(s.now().Add(-window))).Scan(&fresh, &enabled, &lastFinished, &changes)
	if err != nil {
		return h, err
	}
	if enabled > 0 {
		h.Freshness = float64(fresh) / float64(enabled)
	}
	if lastFinished.Valid {
		h.LastFinishedAge = s.now().Sub(time.UnixMilli(lastFinished.Int64))
	}
	h.ChangelogRows = changes
	return h, nil
}
