package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode"
)

type SearchParams struct {
	Query          string
	PlaceIDs       []string
	Countries      []string
	RemoteOnly     bool
	Types          []string
	RoleTypes      []string
	YearGroups     []string
	Sponsorship    []string
	Seniorities    []string
	Functions      []string
	Employment     []string
	Workplaces     []string
	CompanyIDs     []string
	SalaryMinMinor int64
	Currency       string
	PostedSince    *time.Time
	ClosesBefore   *time.Time
	Limit          int
	Offset         int
	Mode           string
	QueryVector    []byte
	VectorModel    string

	onlyIDs  []string
	rawLimit int
}

type Salary struct {
	MinMinor int64  `json:"minMinor"`
	MaxMinor int64  `json:"maxMinor"`
	Currency string `json:"currency"`
	Period   string `json:"period"`
}

type JobSummary struct {
	ID           string     `json:"id"`
	Title        string     `json:"title"`
	Company      string     `json:"company"`
	CompanyID    string     `json:"companyId"`
	Locations    []string   `json:"locations"`
	CountryCodes []string   `json:"countryCodes"`
	WorkMode     string     `json:"workMode"`
	Type         string     `json:"type"`
	Seniority    string     `json:"seniority"`
	Function     string     `json:"function"`
	Employment   string     `json:"employmentType"`
	Regions      []string   `json:"remoteRegions"`
	Salary       *Salary    `json:"salary,omitempty"`
	PostedAt     *time.Time `json:"postedAt,omitempty"`
	ClosesAt     *time.Time `json:"closesAt,omitempty"`
	FirstSeenAt  time.Time  `json:"firstSeenAt"`
	ApplyURL     string     `json:"applyUrl"`
	Snippet      string     `json:"snippet"`
	Careers
}

func (j JobSummary) OpenedAt() time.Time {
	if j.PostedAt != nil && !j.PostedAt.IsZero() && j.PostedAt.Before(j.FirstSeenAt) {
		return *j.PostedAt
	}
	return j.FirstSeenAt
}

type Careers struct {
	RoleType        string     `json:"roleType"`
	YearEligibility []string   `json:"yearEligibility"`
	OpensAt         *time.Time `json:"opensAt,omitempty"`
	Sponsorship     string     `json:"sponsorship"`
}

func (c *Careers) scan(roleType sql.NullString, years string, opens sql.NullInt64) error {
	c.RoleType = roleType.String
	c.OpensAt = timeFromMilli(opens)
	return json.Unmarshal([]byte(years), &c.YearEligibility)
}

const (
	defaultSearchLimit = 20
	maxSearchLimit     = 50
	snippetRunes       = 240
)

const (
	semanticCandidates = 1000
	fusionDepth        = 200
	rrfK               = 60
)

func (s *Store) SearchJobs(ctx context.Context, p SearchParams) ([]JobSummary, error) {
	if (p.Mode == "semantic" || p.Mode == "hybrid") && len(p.QueryVector) > 0 && p.VectorModel != "" {
		return s.vectorSearch(ctx, p)
	}
	return s.keywordSearch(ctx, p)
}

func (s *Store) vectorSearch(ctx context.Context, p SearchParams) ([]JobSummary, error) {
	nearest, err := s.nearest(ctx, p.VectorModel, p.QueryVector, semanticCandidates)
	if err != nil {
		return nil, err
	}
	filtered := p
	filtered.Query, filtered.onlyIDs, filtered.rawLimit, filtered.Offset = "", nonNil(nearest), fusionDepth, 0
	semantic, err := s.keywordSearch(ctx, filtered)
	if err != nil {
		return nil, err
	}
	ranked := semantic
	if p.Mode == "hybrid" && ftsQuery(p.Query) != "" {
		keyword := p
		keyword.rawLimit, keyword.Offset = fusionDepth, 0
		lexical, err := s.keywordSearch(ctx, keyword)
		if err != nil {
			return nil, err
		}
		ranked = fuse(lexical, semantic)
	}
	start := min(max(p.Offset, 0), len(ranked))
	end := min(start+clampLimit(p.Limit), len(ranked))
	return ranked[start:end], nil
}

func fuse(lists ...[]JobSummary) []JobSummary {
	score := map[string]float64{}
	byID := map[string]JobSummary{}
	for _, list := range lists {
		for rank, j := range list {
			score[j.ID] += 1 / float64(rrfK+rank+1)
			byID[j.ID] = j
		}
	}
	out := make([]JobSummary, 0, len(byID))
	for _, j := range byID {
		out = append(out, j)
	}
	slices.SortFunc(out, func(a, b JobSummary) int {
		switch {
		case score[a.ID] > score[b.ID]:
			return -1
		case score[a.ID] < score[b.ID]:
			return 1
		default:
			return strings.Compare(a.ID, b.ID)
		}
	})
	return out
}

func (s *Store) keywordSearch(ctx context.Context, p SearchParams) ([]JobSummary, error) {
	q, args := buildSearch(p, s.pg)
	rows, err := s.read.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []JobSummary
	for rows.Next() {
		var j JobSummary
		var locations, countries, description, regions string
		var posted, closes sql.NullInt64
		var firstSeen int64
		var salaryMin, salaryMax sql.NullInt64
		var currency, period, roleType sql.NullString
		var years string
		var opens sql.NullInt64
		if err := rows.Scan(&j.ID, &j.Title, &j.Company, &j.CompanyID, &locations, &countries, &j.WorkMode, &j.Type, &j.Seniority,
			&j.Function, &j.Employment, &regions, &salaryMin, &salaryMax, &currency, &period, &posted, &closes, &firstSeen, &j.ApplyURL, &description,
			&roleType, &years, &opens, &j.Sponsorship); err != nil {
			return nil, err
		}
		if err := j.scan(roleType, years, opens); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(locations), &j.Locations); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(regions), &j.Regions); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(countries), &j.CountryCodes); err != nil {
			return nil, err
		}
		if salaryMin.Valid && currency.Valid {
			j.Salary = &Salary{MinMinor: salaryMin.Int64, MaxMinor: salaryMax.Int64, Currency: currency.String, Period: period.String}
		}
		j.PostedAt = timeFromMilli(posted)
		j.ClosesAt = timeFromMilli(closes)
		j.FirstSeenAt = time.UnixMilli(firstSeen).UTC()
		j.Snippet = snippet(description)
		out = append(out, j)
	}
	return out, rows.Err()
}

func buildSearch(p SearchParams, pg bool) (string, []any) {
	var b strings.Builder
	var args []any
	match := ftsQuery(p.Query)
	b.WriteString(`SELECT j.id, j.title, c.name, c.id, j.locations_raw, j.country_codes, j.work_mode, j.opportunity_type, j.level,
			j.function, j.employment_type, j.remote_regions,
			j.salary_min_minor, j.salary_max_minor, j.salary_currency, j.salary_period, j.posted_at, j.closes_at,
			j.first_seen_at, j.apply_url, substr(j.description_md, 1, 2000),
			j.role_type, j.year_eligibility, j.opens_at, j.sponsorship
		FROM jobs j JOIN companies c ON c.id = j.company_id`)
	switch {
	case match != "" && pg:
		b.WriteString(` JOIN jobs_fts ON jobs_fts.rowid = j.rowid AND jobs_fts.tsv @@ websearch_to_tsquery('english', ?)`)
		args = append(args, match)
	case match != "":
		b.WriteString(` JOIN jobs_fts ON jobs_fts.rowid = j.rowid AND jobs_fts MATCH ?`)
		args = append(args, match)
	}
	b.WriteString(` WHERE j.status = 'open' AND j.duplicate_of IS NULL`)
	anyOf := func(column string, values []string) {
		if len(values) == 0 {
			return
		}
		encoded, _ := json.Marshal(values)
		b.WriteString(` AND `)
		b.WriteString(column)
		b.WriteString(` IN (`)
		b.WriteString(jsonValues(pg, "?"))
		b.WriteString(`)`)
		args = append(args, string(encoded))
	}
	overlaps := func(column string, values []string) {
		if len(values) == 0 {
			return
		}
		encoded, _ := json.Marshal(values)
		b.WriteString(` AND EXISTS (SELECT 1 FROM (`)
		b.WriteString(jsonValues(pg, column))
		b.WriteString(`) v WHERE v.value IN (`)
		b.WriteString(jsonValues(pg, "?"))
		b.WriteString(`))`)
		args = append(args, string(encoded))
	}
	overlaps("j.place_ids", p.PlaceIDs)
	overlaps("j.country_codes", p.Countries)
	anyOf("j.opportunity_type", p.Types)
	anyOf("j.role_type", p.RoleTypes)
	anyOf("j.sponsorship", p.Sponsorship)
	if len(p.YearGroups) > 0 {
		encoded, _ := json.Marshal(p.YearGroups)
		b.WriteString(` AND (j.year_eligibility IN ('[]', '[ ]') OR EXISTS (SELECT 1 FROM (`)
		b.WriteString(jsonValues(pg, "j.year_eligibility"))
		b.WriteString(`) v WHERE v.value IN (`)
		b.WriteString(jsonValues(pg, "?"))
		b.WriteString(`)))`)
		args = append(args, string(encoded))
	}
	anyOf("j.level", p.Seniorities)
	anyOf("j.function", p.Functions)
	anyOf("j.employment_type", p.Employment)
	anyOf("j.work_mode", p.Workplaces)
	anyOf("j.company_id", p.CompanyIDs)
	if p.onlyIDs != nil {
		encoded, _ := json.Marshal(p.onlyIDs)
		b.WriteString(` AND j.id IN (`)
		b.WriteString(jsonValues(pg, "?"))
		b.WriteString(`)`)
		args = append(args, string(encoded))
	}
	if p.RemoteOnly {
		b.WriteString(` AND j.work_mode = 'remote'`)
	}
	if p.SalaryMinMinor > 0 {
		b.WriteString(` AND j.salary_max_minor >= ?`)
		args = append(args, p.SalaryMinMinor)
		if p.Currency != "" {
			b.WriteString(` AND j.salary_currency = ?`)
			args = append(args, p.Currency)
		}
	}
	if p.PostedSince != nil {
		b.WriteString(` AND COALESCE(j.posted_at, j.first_seen_at) >= ?`)
		args = append(args, p.PostedSince.UnixMilli())
	}
	if p.ClosesBefore != nil {
		b.WriteString(` AND j.closes_at IS NOT NULL AND j.closes_at <= ?`)
		args = append(args, p.ClosesBefore.UnixMilli())
	}
	switch {
	case p.onlyIDs != nil:
		encoded, _ := json.Marshal(p.onlyIDs)
		if pg {
			b.WriteString(` ORDER BY array_position(ARRAY(`)
			b.WriteString(jsonValues(pg, "?"))
			b.WriteString(`), j.id)`)
		} else {
			b.WriteString(` ORDER BY (SELECT key FROM json_each(?) WHERE value = j.id)`)
		}
		args = append(args, string(encoded))
	case match != "" && pg:
		b.WriteString(` ORDER BY ts_rank(jobs_fts.tsv, websearch_to_tsquery('english', ?), 1) DESC, j.first_seen_at DESC`)
		args = append(args, match)
	case match != "":
		b.WriteString(` ORDER BY bm25(jobs_fts, 10.0, 4.0, 2.0, 1.0), j.first_seen_at DESC`)
	default:
		b.WriteString(` ORDER BY COALESCE(j.posted_at, j.first_seen_at) DESC`)
	}
	limit := clampLimit(p.Limit)
	if p.rawLimit > 0 {
		limit = p.rawLimit
	}
	b.WriteString(` LIMIT ? OFFSET ?`)
	args = append(args, limit, max(p.Offset, 0))
	return b.String(), args
}

func clampLimit(n int) int {
	switch {
	case n <= 0:
		return defaultSearchLimit
	case n > maxSearchLimit:
		return maxSearchLimit
	default:
		return n
	}
}

func ftsQuery(query string) string {
	var terms []string
	for _, word := range strings.FieldsFunc(query, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '+' && r != '#'
	}) {
		if word == "OR" {
			terms = append(terms, word)
			continue
		}
		terms = append(terms, `"`+strings.ReplaceAll(word, `"`, `""`)+`"`)
	}
	for len(terms) > 0 && terms[0] == "OR" {
		terms = terms[1:]
	}
	for len(terms) > 0 && terms[len(terms)-1] == "OR" {
		terms = terms[:len(terms)-1]
	}
	return strings.Join(terms, " ")
}

func snippet(markdown string) string {
	text := strings.Join(strings.FieldsFunc(markdown, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune("#*_`>|", r)
	}), " ")
	runes := []rune(text)
	if len(runes) <= snippetRunes {
		return text
	}
	return string(runes[:snippetRunes]) + "…"
}
