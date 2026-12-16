package store

import (
	"context"
	"testing"

	"tadpole.work/tadpole/pkg/embed"
	"tadpole.work/tadpole/pkg/normalize"
)

func TestSemanticAndHybridSearch(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	company := seedCompanies(t, s, 1)[0]
	_ = s.CreateRun(ctx, "seed", "manual")
	jobs := []normalize.Job{
		job("swe", "Software Engineer", "gb:london", "GB", "Backend services in Go."),
		job("ds", "Data Scientist", "gb:london", "GB", "Models and statistics."),
		job("sre", "Site Reliability Engineer", "us:ny:new-york", "US", "On-call for Go services."),
	}
	if _, err := s.RecordCrawl(ctx, CrawlOutcome{RunID: "seed", CompanyID: company, Status: "ok", ListedExternalIDs: []string{"swe", "ds", "sre"}, Jobs: jobs}); err != nil {
		t.Fatal(err)
	}
	vec := func(x, y float32) []byte { return embed.Quantize([]float32{x, y}) }
	if err := s.SaveVectors(ctx, "m", []VectorItem{
		{JobID: JobID(company, "swe"), ContentHash: jobs[0].ContentHash, Vector: vec(1, 0)},
		{JobID: JobID(company, "ds"), ContentHash: jobs[1].ContentHash, Vector: vec(0, 1)},
		{JobID: JobID(company, "sre"), ContentHash: jobs[2].ContentHash, Vector: vec(0.8, 0.2)},
	}); err != nil {
		t.Fatal(err)
	}
	got, err := s.JobVectors(ctx, "m", []string{JobID(company, "ds"), "missing"})
	if err != nil || len(got) != 1 || string(got[JobID(company, "ds")]) != string(vec(0, 1)) {
		t.Fatalf("job vectors = %v, %v", got, err)
	}
	titles := func(p SearchParams) []string {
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
	query := vec(1, 0.05)
	semantic := titles(SearchParams{Mode: "semantic", QueryVector: query, VectorModel: "m"})
	if len(semantic) != 3 || semantic[0] != "Software Engineer" || semantic[1] != "Site Reliability Engineer" {
		t.Fatalf("semantic order: %v", semantic)
	}
	if got := titles(SearchParams{Mode: "semantic", QueryVector: query, VectorModel: "m", Countries: []string{"US"}}); len(got) != 1 || got[0] != "Site Reliability Engineer" {
		t.Fatalf("filters apply to semantic results: %v", got)
	}
	if got := titles(SearchParams{Mode: "hybrid", Query: "on-call", QueryVector: query, VectorModel: "m"}); got[0] != "Site Reliability Engineer" {
		t.Fatalf("a keyword match plus a close vector should rank first in hybrid: %v", got)
	}
	if got := titles(SearchParams{Mode: "semantic", QueryVector: query, VectorModel: "other"}); len(got) != 0 {
		t.Fatalf("vectors from another model are ignored: %v", got)
	}
	if need, err := s.JobsNeedingVectors(ctx, "m", 10); err != nil || len(need) != 0 {
		t.Fatalf("all jobs have current vectors: %v %v", need, err)
	}
	if need, _ := s.JobsNeedingVectors(ctx, "m2", 10); len(need) != 3 {
		t.Fatalf("a new model needs every job re-embedded: %d", len(need))
	}
}
