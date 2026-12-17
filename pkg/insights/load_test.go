package insights_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tadpole.work/tadpole/pkg/insights"
	"tadpole.work/tadpole/pkg/store"
)

func openStore(t *testing.T) (*store.Store, *sql.DB) {
	t.Helper()
	ctx := context.Background()
	path, driver := filepath.Join(t.TempDir(), "tadpole.db"), "sqlite"
	if base := os.Getenv("TADPOLE_TEST_POSTGRES"); base != "" {
		path, driver = pgSchema(t, base), store.PostgresDriver
	}
	st, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	db, err := sql.Open(driver, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return st, db
}

func pgSchema(t *testing.T, base string) string {
	t.Helper()
	db, err := sql.Open(store.PostgresDriver, base)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	schema := fmt.Sprintf("t_insights_%d", time.Now().UnixNano())
	if _, err := db.Exec(`CREATE SCHEMA ` + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if db, err := sql.Open(store.PostgresDriver, base); err == nil {
			_, _ = db.Exec(`DROP SCHEMA ` + schema + ` CASCADE`)
			db.Close()
		}
	})
	sep := "?"
	if strings.Contains(base, "?") {
		sep = "&"
	}
	return base + sep + "search_path=" + schema
}

type row struct {
	id, title, opp, status, countries, currency, period, function, level string
	firstSeen, posted                                                    time.Time
	min, max                                                             int64
	dupOf                                                                string
}

func insert(t *testing.T, db *sql.DB, companyID string, r row) {
	t.Helper()
	nullStr := func(s string) any {
		if s == "" {
			return nil
		}
		return s
	}
	nullInt := func(v int64) any {
		if v == 0 {
			return nil
		}
		return v
	}
	var posted any
	if !r.posted.IsZero() {
		posted = r.posted.UnixMilli()
	}
	if r.countries == "" {
		r.countries = "[]"
	}
	if r.status == "" {
		r.status = "closed"
	}
	if r.function == "" {
		r.function = "other"
	}
	if r.level == "" {
		r.level = "unspecified"
	}
	if _, err := db.Exec(`INSERT INTO jobs (id, company_id, external_id, title, description_md, apply_url, work_mode, opportunity_type,
		opportunity_confidence, seniority, dedup_key, content_hash, row_hash, simhash, first_seen_at, last_seen_at, updated_at,
		status, country_codes, salary_min_minor, salary_max_minor, salary_currency, salary_period, function, level, posted_at, duplicate_of)
		VALUES (?, ?, ?, ?, '', 'https://x', 'onsite', ?, 1, 'intern', ?, 'c', 'r', 0, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.id, companyID, r.id, r.title, r.opp, r.id, r.firstSeen.UnixMilli(), r.firstSeen.UnixMilli(), r.firstSeen.UnixMilli(),
		r.status, r.countries, nullInt(r.min), nullInt(r.max), nullStr(r.currency), nullStr(r.period), r.function, r.level,
		posted, nullStr(r.dupOf)); err != nil {
		t.Fatal(err)
	}
}

func at(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 9, 0, 0, 0, time.UTC) }

func TestLoadProgrammesAndSalaries(t *testing.T) {
	ctx := context.Background()
	st, db := openStore(t)
	if _, err := st.AddCompanies(ctx, []store.Seed{{Name: "Acme", ATS: "lever", BoardSlug: "acme"}, {Name: "Beta", ATS: "lever", BoardSlug: "beta"}}); err != nil {
		t.Fatal(err)
	}
	acme, beta := store.CompanyID("lever", "acme"), store.CompanyID("lever", "beta")
	insert(t, db, acme, row{id: "old", title: "Engineer", opp: "not_early_careers", firstSeen: at(2023, time.January, 1)})
	insert(t, db, acme, row{id: "i24", title: "Summer Internship 2024", opp: "summer_internship", firstSeen: at(2023, time.September, 4), posted: at(2023, time.September, 1)})
	insert(t, db, acme, row{id: "i25", title: "Summer Internship 2025", opp: "summer_internship", firstSeen: at(2024, time.September, 9), posted: at(2024, time.September, 2)})
	insert(t, db, acme, row{id: "i25b", title: "Summer Internship 2025", opp: "summer_internship", firstSeen: at(2024, time.September, 12), dupOf: "i25"})
	insert(t, db, beta, row{id: "b1", title: "Graduate Scheme 2026", opp: "graduate_scheme", firstSeen: at(2025, time.October, 1), status: "open"})

	progs, err := insights.LoadProgrammes(ctx, st.Reader(), insights.LoadOptions{CompanyIDs: []string{acme}})
	if err != nil {
		t.Fatal(err)
	}
	if len(progs) != 1 || progs[0].Company != "Acme" || len(progs[0].Openings) != 2 || progs[0].Openings[0].Censored {
		t.Fatalf("programmes: %+v", progs)
	}
	pr, ok := insights.Predict(progs[0], at(2025, time.March, 1))
	if !ok || !pr.At.Equal(at(2025, time.September, 6).Add(12*time.Hour)) || pr.Basis != 2 {
		t.Fatalf("prediction %+v %v", pr, ok)
	}
	all, err := insights.LoadProgrammes(ctx, st.Reader(), insights.LoadOptions{})
	if err != nil || len(all) != 2 {
		t.Fatalf("all programmes: %+v %v", all, err)
	}
	if _, ok := insights.Predict(all[0], at(2026, time.January, 1)); ok && all[0].Open {
		t.Fatal("open programme predicted")
	}
	for _, p := range all {
		if p.CompanyID == beta && (!p.Open || !p.Openings[0].Censored) {
			t.Fatalf("beta: %+v", p)
		}
	}
	posted, err := insights.LoadProgrammes(ctx, st.Reader(), insights.LoadOptions{Date: insights.Posted})
	if err != nil || len(posted) != 1 || !posted[0].Openings[0].At.Equal(at(2023, time.September, 1)) {
		t.Fatalf("posted-date programmes: %+v %v", posted, err)
	}

	for i := range 22 {
		countries := `["GB"]`
		if i == 21 {
			countries = `["GB","US"]`
		}
		insert(t, db, beta, row{id: fmt.Sprintf("s%d", i), title: "Data Analyst", opp: "not_early_careers", countries: countries,
			currency: "GBP", period: "year", min: 40_000_00, max: 50_000_00, function: "data", level: "entry",
			firstSeen: at(2026, time.March, 1+i)})
	}
	insert(t, db, beta, row{id: "s-old", title: "Data Analyst", opp: "not_early_careers", countries: `["GB"]`,
		currency: "GBP", period: "year", min: 10_000_00, function: "data", level: "entry", firstSeen: at(2020, time.March, 1)})
	sal, err := insights.LoadSalaryPostings(ctx, st.Reader(), at(2025, time.January, 1))
	if err != nil {
		t.Fatal(err)
	}
	cells := insights.Cells(sal, insights.MinSample)
	if len(cells) != 1 || cells[0].N != 21 || cells[0].MedianMinor != 45_000_00 || !cells[0].To.Equal(at(2026, time.March, 21)) {
		t.Fatalf("cells: %+v", cells)
	}
}
