package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"tadpole.work/tadpole/pkg/careers"
	"tadpole.work/tadpole/pkg/normalize"
	"tadpole.work/tadpole/pkg/tags"
)

const (
	careersTaggerSetting = "careers_tagger"
	tagBatch             = 500
)

type untaggedJob struct {
	id      string
	input   careers.Posting
	general tags.Posting
}

const taggerVersion = careers.Version + "." + tags.Version

func (s *Store) Retag(ctx context.Context) error {
	version, err := s.Setting(ctx, careersTaggerSetting)
	if err != nil || version == taggerVersion {
		return err
	}
	after := ""
	for {
		var batch []untaggedJob
		err := s.inTx(ctx, func(tx *sql.Tx) error {
			var err error
			if batch, err = selectJobs(ctx, tx, `id > ? ORDER BY id`, after); err != nil {
				return err
			}
			return tagJobs(ctx, tx, batch)
		})
		if err != nil {
			return err
		}
		if len(batch) == 0 {
			return s.SetSetting(ctx, careersTaggerSetting, taggerVersion)
		}
		after = batch[len(batch)-1].id
	}
}

func tagUntagged(ctx context.Context, tx *sql.Tx) error {
	for {
		batch, err := selectJobs(ctx, tx, `role_type IS NULL`)
		if err != nil || len(batch) == 0 {
			return err
		}
		if err := tagJobs(ctx, tx, batch); err != nil {
			return err
		}
	}
}

func tagJobs(ctx context.Context, tx *sql.Tx, batch []untaggedJob) error {
	if len(batch) == 0 {
		return nil
	}
	update, err := tx.PrepareContext(ctx, `UPDATE jobs SET opportunity_type = ?, opportunity_confidence = ?, role_type = ?,
		year_eligibility = ?, opens_at = ?, sponsorship = ?, level = ?, function = ?, employment_type = ?, work_mode = ?,
		remote_regions = ? WHERE id = ?`)
	if err != nil {
		return err
	}
	defer update.Close()
	for _, j := range batch {
		cls := normalize.Classify(j.input.Title, j.input.Description)
		j.input.OpportunityType = cls.Type
		t := careers.Tag(j.input)
		g := tags.Tag(j.general)
		years, _ := json.Marshal(nonNil(t.YearEligibility))
		regions, _ := json.Marshal(g.RemoteRegions)
		if _, err := update.ExecContext(ctx, cls.Type, cls.Confidence, t.RoleType, string(years), optionalUnixMilli(t.OpensAt), t.Sponsorship,
			g.Level, g.Function, g.EmploymentType, g.Workplace, string(regions), j.id); err != nil {
			return err
		}
	}
	return nil
}

func selectJobs(ctx context.Context, tx *sql.Tx, where string, args ...any) ([]untaggedJob, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, title, description_md, COALESCE(posted_at, first_seen_at),
		locations_raw, country_codes, work_mode
		FROM jobs WHERE `+where+` LIMIT ?`, append(args, tagBatch)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []untaggedJob
	for rows.Next() {
		var j untaggedJob
		var seen int64
		var locations, countries string
		if err := rows.Scan(&j.id, &j.input.Title, &j.input.Description, &seen,
			&locations, &countries, &j.general.WorkMode); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(locations), &j.general.LocationsRaw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(countries), &j.general.CountryCodes); err != nil {
			return nil, err
		}
		j.general.Title, j.general.Description = j.input.Title, j.input.Description
		j.input.Seen = time.UnixMilli(seen)
		out = append(out, j)
	}
	return out, rows.Err()
}
