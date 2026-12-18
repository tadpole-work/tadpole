package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"tadpole.work/tadpole/pkg/normalize"
)

func openTemp(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tadpole.db")
	if base := os.Getenv("TADPOLE_TEST_POSTGRES"); base != "" {
		path = tempSchema(t, base)
	}
	s, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, path
}

func TestOpenMigratesOnceAndRejectsNewerSchema(t *testing.T) {
	ctx := context.Background()
	s, path := openTemp(t)
	names, _ := s.migrationNames()
	if v, err := s.SchemaVersion(ctx); err != nil || v != len(names) {
		t.Fatalf("version = %d, %v", v, err)
	}
	again, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	bump := "PRAGMA user_version = 99"
	if again.pg {
		bump = "INSERT INTO schema_version (version) VALUES (99)"
	}
	if _, err := again.write.ExecContext(ctx, bump); err != nil {
		t.Fatal(err)
	}
	again.Close()
	if _, err := Open(ctx, path); !errors.Is(err, ErrSchemaTooNew) {
		t.Fatalf("want ErrSchemaTooNew, got %v", err)
	}
}

func TestIDsAreDeterministic(t *testing.T) {
	a, b := CompanyID("greenhouse", "acme"), CompanyID("greenhouse", "acme")
	if a != b || a == CompanyID("lever", "acme") || len(a) != 22 {
		t.Fatalf("company ids: %q %q", a, b)
	}
	if first, again := JobID(a, "1"), JobID(a, "1"); first != again || first == JobID(a, "2") {
		t.Fatal("job ids are not stable per external id")
	}
}

func seedCompanies(t *testing.T, s *Store, n int) []string {
	t.Helper()
	var seeds []Seed
	var ids []string
	for i := range n {
		slug := fmt.Sprintf("co%d", i)
		seeds = append(seeds, Seed{Name: slug, ATS: "greenhouse", BoardSlug: slug, Sectors: []string{"tech"}})
		ids = append(ids, CompanyID("greenhouse", slug))
	}
	added, err := s.AddCompanies(context.Background(), seeds)
	if err != nil || added != n {
		t.Fatalf("added %d, %v", added, err)
	}
	if again, err := s.AddCompanies(context.Background(), seeds); err != nil || again != 0 {
		t.Fatalf("re-adding seeds added %d, %v", again, err)
	}
	return ids
}

func TestConcurrentClaimsNeverOverlap(t *testing.T) {
	ctx := context.Background()
	first, path := openTemp(t)
	seedCompanies(t, first, 40)
	second, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()

	claimed := map[string]int{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for worker, s := range []*Store{first, second, first, second} {
		wg.Go(func() {
			for {
				got, err := s.ClaimDue(ctx, ClaimParams{Owner: fmt.Sprint(worker), Lease: time.Minute, Limit: 3})
				if err != nil {
					t.Error(err)
					return
				}
				if len(got) == 0 {
					return
				}
				mu.Lock()
				for _, c := range got {
					claimed[c.ID]++
				}
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if len(claimed) != 40 {
		t.Fatalf("claimed %d companies, want 40", len(claimed))
	}
	for id, n := range claimed {
		if n != 1 {
			t.Fatalf("%s claimed %d times", id, n)
		}
	}
}

func TestExpiredLeaseCanBeReclaimed(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	seedCompanies(t, s, 1)
	start := time.Now()
	s.now = func() time.Time { return start }
	if got, _ := s.ClaimDue(ctx, ClaimParams{Owner: "a", Lease: time.Minute, Limit: 10}); len(got) != 1 {
		t.Fatal("first claim failed")
	}
	if got, _ := s.ClaimDue(ctx, ClaimParams{Owner: "b", Lease: time.Minute, Limit: 10}); len(got) != 0 {
		t.Fatal("a live lease was claimed twice")
	}
	s.now = func() time.Time { return start.Add(2 * time.Minute) }
	if got, _ := s.ClaimDue(ctx, ClaimParams{Owner: "b", Lease: time.Minute, Limit: 10}); len(got) != 1 {
		t.Fatal("an expired lease was not reclaimed")
	}
}

func job(ext, title, place, country, description string) normalize.Job {
	return normalize.Job{
		ExternalID: ext, Title: title, DescriptionMD: description, ApplyURL: "https://jobs.example/" + ext,
		PlaceIDs: []string{place}, LocationsRaw: []string{place}, CountryCodes: []string{country},
		WorkMode: "onsite", RuleType: "not_early_careers", RuleTypeConfidence: 0.9,
		Seniority: normalize.Seniority(title), DedupKey: ext, ContentHash: ext + description, SimHash: int64(len(ext)),
	}
}

func TestSearchRanksAndFilters(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	ids := seedCompanies(t, s, 1)
	if err := s.CreateRun(ctx, "run1", "manual"); err != nil {
		t.Fatal(err)
	}
	rust := job("1", "Senior Rust Engineer", "gb:london", "GB", "Build trading systems in Rust.")
	goJob := job("2", "Backend Engineer", "us:ny:new-york", "US", "Go services. Some Rust a plus.")
	intern := job("3", "Software Engineering Intern", "gb:london", "GB", "Summer internship in Python.")
	if _, err := s.RecordCrawl(ctx, CrawlOutcome{RunID: "run1", CompanyID: ids[0], Status: "ok",
		ListedExternalIDs: []string{"1", "2", "3"}, Jobs: []normalize.Job{rust, goJob, intern}}); err != nil {
		t.Fatal(err)
	}

	titles := func(p SearchParams) []string {
		t.Helper()
		got, err := s.SearchJobs(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, j := range got {
			out = append(out, j.Title)
		}
		return out
	}
	if got := titles(SearchParams{Query: "rust"}); len(got) != 2 || got[0] != "Senior Rust Engineer" {
		t.Fatalf("rust: %v", got)
	}
	if got := titles(SearchParams{Query: "rust", Countries: []string{"US"}}); len(got) != 1 || got[0] != "Backend Engineer" {
		t.Fatalf("rust in US: %v", got)
	}
	if got := titles(SearchParams{PlaceIDs: []string{"gb:london"}, Seniorities: []string{"intern"}}); len(got) != 1 {
		t.Fatalf("london interns: %v", got)
	}
	if got := titles(SearchParams{Query: `engineer" OR (`}); len(got) != 3 {
		t.Fatalf("punctuation in the query must not break FTS: %v", got)
	}
	if got := titles(SearchParams{}); len(got) != 3 {
		t.Fatalf("empty query lists open jobs: %v", got)
	}
}

func TestTagPassFillsGeneralTags(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	ids := seedCompanies(t, s, 1)
	if err := s.CreateRun(ctx, "run1", "manual"); err != nil {
		t.Fatal(err)
	}
	remote := job("1", "Data Engineer", "gb:london", "GB", "You have 3+ years of experience. This role is fully remote within the UK.")
	remote.WorkMode = "unknown"
	lead := job("2", "Head of Design", "gb:london", "GB", "Lead the design team.")
	berlin := job("3", "Senior Backend Engineer", "de:berlin", "DE", "Hybrid, 2 days a week in the office.")
	berlin.WorkMode = "hybrid"
	if _, err := s.RecordCrawl(ctx, CrawlOutcome{RunID: "run1", CompanyID: ids[0], Status: "ok",
		ListedExternalIDs: []string{"1", "2", "3"}, Jobs: []normalize.Job{remote, lead, berlin}}); err != nil {
		t.Fatal(err)
	}
	got, err := s.SearchJobs(ctx, SearchParams{Seniorities: []string{"mid"}, Workplaces: []string{"remote"}, Countries: []string{"GB"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Title != "Data Engineer" || got[0].Function != "data" || got[0].WorkMode != "remote" ||
		len(got[0].Regions) != 1 || got[0].Regions[0] != "GB" {
		t.Fatalf("mid remote GB: %+v", got)
	}
	got, err = s.SearchJobs(ctx, SearchParams{Functions: []string{"design"}, Seniorities: []string{"lead"}})
	if err != nil || len(got) != 1 || got[0].Title != "Head of Design" {
		t.Fatalf("design leads: %+v %v", got, err)
	}
	got, err = s.SearchJobs(ctx, SearchParams{Seniorities: []string{"senior"}, Workplaces: []string{"hybrid"}, Countries: []string{"DE"}})
	if err != nil || len(got) != 1 || got[0].Employment != "full_time" {
		t.Fatalf("senior hybrid DE: %+v %v", got, err)
	}
}

func tempSchema(t *testing.T, base string) string {
	t.Helper()
	db, err := sql.Open(PostgresDriver, base)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	name := strings.ToLower(strings.NewReplacer("/", "_", "#", "_").Replace(t.Name()))
	schema := fmt.Sprintf("t_%.30s_%d", name, time.Now().UnixNano())
	if _, err := db.Exec(`CREATE SCHEMA ` + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if db, err := sql.Open(PostgresDriver, base); err == nil {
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

func TestATSMigrationKeepsJobs(t *testing.T) {
	ctx := context.Background()
	s, path := openTemp(t)
	if s.pg {
		t.Skip("the table rebuild is SQLite only")
	}
	ids := seedCompanies(t, s, 1)
	if err := s.CreateRun(ctx, "run1", "manual"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordCrawl(ctx, CrawlOutcome{RunID: "run1", CompanyID: ids[0], Status: "ok", ListedExternalIDs: []string{"1"},
		Jobs: []normalize.Job{job("1", "Backend Engineer", "gb:london", "GB", "Go services.")}}); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{"ALTER TABLE companies DROP COLUMN listed", "ALTER TABLE companies DROP COLUMN origin", "PRAGMA user_version = 5"} {
		if _, err := s.write.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	again, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	var jobs, results int
	if err := again.write.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM jobs), (SELECT count(*) FROM crawl_results)`).Scan(&jobs, &results); err != nil {
		t.Fatal(err)
	}
	if jobs != 1 || results != 1 {
		t.Fatalf("rebuilding companies lost rows: jobs=%d crawl_results=%d", jobs, results)
	}
	if _, err := again.AddCompanies(ctx, []Seed{{Name: "Hugging Face", ATS: "workable", BoardSlug: "huggingface"}}); err != nil {
		t.Fatalf("a workable company: %v", err)
	}
	var fk int
	if err := again.write.QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("foreign keys left off: %d %v", fk, err)
	}
}

func TestGenericATSAccepted(t *testing.T) {
	s, _ := openTemp(t)
	board := "https://careers.acme.example/jobs"
	n, err := s.AddCompanies(context.Background(), []Seed{{Name: "Acme", ATS: "generic", BoardSlug: board, CareersURL: board}})
	if err != nil || n != 1 {
		t.Fatalf("AddCompanies = %d, %v", n, err)
	}
	if _, err := s.AddCompanies(context.Background(), []Seed{{Name: "Bad", ATS: "nonsense", BoardSlug: "x"}}); err == nil {
		t.Error("the ats_type check should still reject unknown values")
	}
}

func TestPlatformATSAccepted(t *testing.T) {
	s, _ := openTemp(t)
	for _, ats := range []string{"eightfold", "oleeo", "phenom", "avature"} {
		if n, err := s.AddCompanies(context.Background(), []Seed{{Name: "Acme " + ats, ATS: ats, BoardSlug: "acme.example/" + ats}}); err != nil || n != 1 {
			t.Errorf("AddCompanies(%s) = %d, %v", ats, n, err)
		}
	}
}

func TestHarvestedCompaniesStartUnlisted(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	if _, err := s.AddCompanies(ctx, []Seed{
		{Name: "Curated", ATS: "lever", BoardSlug: "curated"},
		{Name: "Asked for", ATS: "lever", BoardSlug: "asked", Origin: OriginUser},
		{Name: "Found", ATS: "lever", BoardSlug: "found", Origin: OriginHarvested},
	}); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	rows, err := s.read.QueryContext(ctx, `SELECT board_slug, origin, listed FROM companies`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var slug, origin string
		var listed int
		if err := rows.Scan(&slug, &origin, &listed); err != nil {
			t.Fatal(err)
		}
		got[slug] = fmt.Sprintf("%s/%d", origin, listed)
	}
	want := map[string]string{"curated": "curated/1", "asked": "user/1", "found": "harvested/0"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
