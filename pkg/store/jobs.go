package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

var ErrNotFound = errors.New("not found")

type JobDetail struct {
	JobSummary
	ExternalID    string     `json:"externalId"`
	ATS           string     `json:"ats"`
	BoardSlug     string     `json:"boardSlug"`
	DescriptionMD string     `json:"descriptionMarkdown"`
	PlaceIDs      []string   `json:"placeIds"`
	CountryCodes  []string   `json:"countryCodes"`
	Rolling       bool       `json:"rolling"`
	Status        string     `json:"status"`
	LastSeenAt    time.Time  `json:"lastSeenAt"`
	ClosedAt      *time.Time `json:"closedAt,omitempty"`
}

func (s *Store) GetJob(ctx context.Context, id string) (JobDetail, error) {
	var j JobDetail
	var locations, places, countries, regions string
	var posted, closes, closed sql.NullInt64
	var firstSeen, lastSeen int64
	var salaryMin, salaryMax sql.NullInt64
	var currency, period, roleType sql.NullString
	var years string
	var opens sql.NullInt64
	err := s.read.QueryRowContext(ctx, `SELECT j.id, j.title, c.name, c.id, c.ats_type, c.board_slug, j.external_id, j.locations_raw,
			j.place_ids, j.country_codes, j.work_mode, j.opportunity_type, j.level, j.function, j.employment_type, j.remote_regions, j.salary_min_minor,
			j.salary_max_minor, j.salary_currency, j.salary_period, j.posted_at, j.closes_at, j.rolling, j.status,
			j.first_seen_at, j.last_seen_at, j.closed_at, j.apply_url, j.description_md,
			j.role_type, j.year_eligibility, j.opens_at, j.sponsorship
		FROM jobs j JOIN companies c ON c.id = j.company_id WHERE j.id = ?`, id).Scan(
		&j.ID, &j.Title, &j.Company, &j.CompanyID, &j.ATS, &j.BoardSlug, &j.ExternalID, &locations, &places, &countries,
		&j.WorkMode, &j.Type, &j.Seniority, &j.Function, &j.Employment, &regions, &salaryMin, &salaryMax, &currency, &period, &posted, &closes,
		&j.Rolling, &j.Status, &firstSeen, &lastSeen, &closed, &j.ApplyURL, &j.DescriptionMD,
		&roleType, &years, &opens, &j.Sponsorship)
	if errors.Is(err, sql.ErrNoRows) {
		return JobDetail{}, ErrNotFound
	}
	if err != nil {
		return JobDetail{}, err
	}
	for dst, src := range map[*[]string]string{&j.Locations: locations, &j.PlaceIDs: places, &j.CountryCodes: countries, &j.Regions: regions} {
		if err := json.Unmarshal([]byte(src), dst); err != nil {
			return JobDetail{}, err
		}
	}
	if salaryMin.Valid && currency.Valid {
		j.Salary = &Salary{MinMinor: salaryMin.Int64, MaxMinor: salaryMax.Int64, Currency: currency.String, Period: period.String}
	}
	j.PostedAt, j.ClosesAt, j.ClosedAt = timeFromMilli(posted), timeFromMilli(closes), timeFromMilli(closed)
	j.FirstSeenAt = time.UnixMilli(firstSeen).UTC()
	j.LastSeenAt = time.UnixMilli(lastSeen).UTC()
	j.Snippet = snippet(j.DescriptionMD)
	return j, j.scan(roleType, years, opens)
}
