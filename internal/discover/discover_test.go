package discover

import (
	"context"
	"errors"
	"testing"

	"tadpole.work/tadpole/internal/source"
)

func TestFromURL(t *testing.T) {
	for in, want := range map[string]Board{
		"https://boards.greenhouse.io/anthropic":                               {"greenhouse", "anthropic"},
		"https://job-boards.greenhouse.io/janestreet/jobs/123":                 {"greenhouse", "janestreet"},
		"https://boards.greenhouse.io/embed/job_board?for=stripe":              {"greenhouse", "stripe"},
		"https://boards-api.greenhouse.io/v1/boards/airbnb/jobs":               {"greenhouse", "airbnb"},
		"https://jobs.lever.co/palantir/abc-123":                               {"lever", "palantir"},
		"https://jobs.ashbyhq.com/openai":                                      {"ashby", "openai"},
		"https://blackrock.wd1.myworkdayjobs.com/en-US/BlackRock_Professional": {"workday", "blackrock/wd1/BlackRock_Professional"},
		"https://citi.wd5.myworkdayjobs.com/2/job/London/Analyst_123":          {"workday", "citi/wd5/2"},
	} {
		got, ok := FromURL(in)
		if !ok || got != want {
			t.Errorf("FromURL(%q) = %+v, %v; want %+v", in, got, ok, want)
		}
	}
	for _, in := range []string{"https://example.com/careers", "not a url", "https://boards.greenhouse.io/"} {
		if got, ok := FromURL(in); ok {
			t.Errorf("FromURL(%q) = %+v, want no match", in, got)
		}
	}
}

type fakeSource struct{ status source.Status }

func (f fakeSource) Host() string { return "fake.example" }
func (f fakeSource) Fetch(context.Context, string, string) (source.Result, error) {
	return source.Result{Status: f.status, Jobs: make([]source.RawJob, 2)}, nil
}

func TestDiscoverProbesUntilABoardAnswers(t *testing.T) {
	sources := source.Registry{
		"greenhouse": fakeSource{source.StatusNotFound},
		"lever":      fakeSource{source.StatusOK},
		"ashby":      fakeSource{source.StatusOK},
	}
	got, err := Discover(context.Background(), sources, "acme")
	if err != nil || got.ATS != "lever" || got.Jobs != 2 {
		t.Fatalf("got %+v, %v", got, err)
	}
	none := source.Registry{"greenhouse": fakeSource{source.StatusNotFound}, "lever": fakeSource{source.StatusNotFound}, "ashby": fakeSource{source.StatusNotFound}}
	if _, err := Discover(context.Background(), none, "acme"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}
