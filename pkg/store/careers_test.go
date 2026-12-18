package store

import (
	"context"
	"strconv"
	"testing"

	"tadpole.work/tadpole/pkg/normalize"
)

func TestCareersTagsAreWrittenAndBackfilled(t *testing.T) {
	ctx := context.Background()
	s, path := openTemp(t)
	ids := seedCompanies(t, s, 1)
	if err := s.CreateRun(ctx, "run1", "manual"); err != nil {
		t.Fatal(err)
	}
	spring := job("1", "Spring Week 2027", "gb:london", "GB", "For first year students. Applications open on 1 November 2026.")
	spring.RuleType = "spring_week"
	if _, err := s.RecordCrawl(ctx, CrawlOutcome{RunID: "run1", CompanyID: ids[0], Status: "ok",
		ListedExternalIDs: []string{"1"}, Jobs: []normalize.Job{spring}}); err != nil {
		t.Fatal(err)
	}
	id := JobID(ids[0], "1")
	assertTagged := func(when string) {
		t.Helper()
		got, err := s.GetJob(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if got.RoleType != "spring_week" || len(got.YearEligibility) != 1 || got.YearEligibility[0] != "first" ||
			got.OpensAt == nil || got.Sponsorship != "unknown" {
			t.Fatalf("%s: %+v", when, got.Careers)
		}
	}
	assertTagged("after ingest")

	if _, err := s.write.ExecContext(ctx, `UPDATE jobs SET role_type = 'other', year_eligibility = '[]', opens_at = NULL`); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSetting(ctx, careersTaggerSetting, "0"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if s.pg {
		if got, err := s.GetJob(ctx, id); err != nil || got.RoleType != "other" {
			t.Fatalf("Postgres Open retagged before serving: %+v %v", got, err)
		}
		if err := s.Retag(ctx); err != nil {
			t.Fatal(err)
		}
	}
	assertTagged("after a tagger version change")
	if v, _ := s.Setting(ctx, careersTaggerSetting); v == "0" {
		t.Fatal("tagger version was not recorded")
	}
}

func TestRetagCoversEveryBatch(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	ids := seedCompanies(t, s, 1)
	if err := s.CreateRun(ctx, "run1", "manual"); err != nil {
		t.Fatal(err)
	}
	total := 2*tagBatch + 1
	jobs := make([]normalize.Job, total)
	listed := make([]string, total)
	for i := range jobs {
		listed[i] = strconv.Itoa(i)
		jobs[i] = job(listed[i], "Spring Week 2027", "gb:london", "GB", "For first year students.")
		jobs[i].RuleType = "spring_week"
	}
	if _, err := s.RecordCrawl(ctx, CrawlOutcome{RunID: "run1", CompanyID: ids[0], Status: "ok",
		ListedExternalIDs: listed, Jobs: jobs}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.write.ExecContext(ctx, `UPDATE jobs SET role_type = 'other'`); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSetting(ctx, careersTaggerSetting, "0"); err != nil {
		t.Fatal(err)
	}
	if err := s.Retag(ctx); err != nil {
		t.Fatal(err)
	}
	var stale int
	if err := s.read.QueryRowContext(ctx, `SELECT COUNT(*) FROM jobs WHERE role_type = 'other'`).Scan(&stale); err != nil {
		t.Fatal(err)
	}
	if stale != 0 {
		t.Fatalf("%d of %d jobs kept their old tags", stale, total)
	}
	if v, _ := s.Setting(ctx, careersTaggerSetting); v != taggerVersion {
		t.Fatalf("tagger version = %q, want %q", v, taggerVersion)
	}
}
