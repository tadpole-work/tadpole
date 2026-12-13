package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"tadpole.work/tadpole/pkg/careers"
)

const (
	careersTaggerSetting = "careers_tagger"
	tagBatch             = 500
)

type untaggedJob struct {
	id    string
	input careers.Posting
}

func (s *Store) retagIfTaggerChanged(ctx context.Context) error {
	version, err := s.Setting(ctx, careersTaggerSetting)
	if err != nil || version == careers.Version {
		return err
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE jobs SET role_type = NULL WHERE role_type IS NOT NULL`); err != nil {
			return err
		}
		if err := tagUntagged(ctx, tx); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)
			ON CONFLICT (key) DO UPDATE SET value = excluded.value`, careersTaggerSetting, careers.Version)
		return err
	})
}

func tagUntagged(ctx context.Context, tx *sql.Tx) error {
	update, err := tx.PrepareContext(ctx, `UPDATE jobs SET role_type = ?, year_eligibility = ?, opens_at = ?, sponsorship = ? WHERE id = ?`)
	if err != nil {
		return err
	}
	defer update.Close()
	for {
		batch, err := nextUntagged(ctx, tx)
		if err != nil || len(batch) == 0 {
			return err
		}
		for _, j := range batch {
			t := careers.Tag(j.input)
			years, _ := json.Marshal(nonNil(t.YearEligibility))
			if _, err := update.ExecContext(ctx, t.RoleType, string(years), optionalUnixMilli(t.OpensAt), t.Sponsorship, j.id); err != nil {
				return err
			}
		}
	}
}

func nextUntagged(ctx context.Context, tx *sql.Tx) ([]untaggedJob, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, title, description_md, opportunity_type, COALESCE(posted_at, first_seen_at)
		FROM jobs WHERE role_type IS NULL LIMIT ?`, tagBatch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []untaggedJob
	for rows.Next() {
		var j untaggedJob
		var seen int64
		if err := rows.Scan(&j.id, &j.input.Title, &j.input.Description, &j.input.OpportunityType, &seen); err != nil {
			return nil, err
		}
		j.input.Seen = time.UnixMilli(seen)
		out = append(out, j)
	}
	return out, rows.Err()
}
