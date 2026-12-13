package store

import (
	"context"
	"fmt"
	"testing"

	"tadpole.work/tadpole/internal/normalize"
)

func BenchmarkRecordCrawlNewBoard(b *testing.B) {
	ctx := context.Background()
	s, err := Open(ctx, b.TempDir()+"/bench.db")
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	if err := s.CreateRun(ctx, "run", "manual"); err != nil {
		b.Fatal(err)
	}
	description := "Build services in Go and Rust, work with Postgres, ship weekly. " + fmt.Sprintf("%0500d", 0)
	b.ResetTimer()
	for i := range b.N {
		slug := fmt.Sprintf("board-%d", i)
		if _, err := s.AddCompanies(ctx, []Seed{{Name: slug, ATS: "greenhouse", BoardSlug: slug}}); err != nil {
			b.Fatal(err)
		}
		jobs := make([]normalize.Job, 50)
		listed := make([]string, 50)
		for k := range jobs {
			ext := fmt.Sprint(k)
			jobs[k] = job(ext, fmt.Sprintf("Engineer %d", k), "gb:london", "GB", description)
			jobs[k].DedupKey = fmt.Sprintf("%s-%d", slug, k)
			listed[k] = ext
		}
		if _, err := s.RecordCrawl(ctx, CrawlOutcome{RunID: "run", CompanyID: CompanyID("greenhouse", slug), Status: "ok",
			ListedExternalIDs: listed, Jobs: jobs}); err != nil {
			b.Fatal(err)
		}
	}
}
