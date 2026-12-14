package discover

import (
	"context"
	"errors"
	"testing"

	"tadpole.work/tadpole/pkg/source"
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
		"https://apply.workable.com/huggingface/j/ABC123/":                     {"workable", "huggingface"},
		"https://jobs.smartrecruiters.com/Experian/744000167019879-analyst":    {"smartrecruiters", "Experian"},
		"https://careers.smartrecruiters.com/Ubisoft2":                         {"smartrecruiters", "Ubisoft2"},
		"https://lunar.teamtailor.com/jobs/123-designer":                       {"teamtailor", "lunar"},
		"https://bunq.recruitee.com/api/offers/":                               {"recruitee", "bunq"},
		"https://clark.jobs.personio.com/job/2894252":                          {"personio", "clark"},
		"https://1komma5grad.jobs.personio.de":                                 {"personio", "1komma5grad"},
	} {
		got, ok := FromURL(in)
		if !ok || got != want {
			t.Errorf("FromURL(%q) = %+v, %v; want %+v", in, got, ok, want)
		}
	}
	for _, in := range []string{"https://example.com/careers", "not a url", "https://boards.greenhouse.io/", "https://www.teamtailor.com/en",
		"https://apply.workable.com/api/v1/widget", "https://app.recruitee.com/"} {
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

func TestBoardsIn(t *testing.T) {
	page := []byte(`<script src="https://bunq.recruitee.com/api/offers/"></script>
		<a href="//boards.greenhouse.io/embed/job_board?for=monzo&b=x">jobs</a>
		{"url":"https:\/\/jobs.ashbyhq.com\/notion\/ff29"} <a href="https://www.teamtailor.com/?utm_campaign=poweredby">x</a>
		<img src="https://images.teamtailor-cdn.com/a.jpg">`)
	got := BoardsIn(page, "Jobs.Example.com")
	want := []Board{{"recruitee", "bunq"}, {"greenhouse", "monzo"}, {"ashby", "notion"}, {"teamtailor", "jobs.example.com"}}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("board %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestSlugsFromHost(t *testing.T) {
	for host, want := range map[string]string{
		"www.personio.com": "personio", "careers.bunq.com": "bunq", "huggingface.co": "huggingface", "jobs.acme.co.uk": "acme",
		"www.frazer-nash.co.uk": "frazer-nash", "jobs.lunar.app": "lunar",
	} {
		if got := slugsFromHost(host); len(got) == 0 || got[0] != want {
			t.Errorf("slugsFromHost(%q) = %v, want %s first", host, got, want)
		}
	}
	if got := slugsFromHost("www.frazer-nash.co.uk"); len(got) != 2 || got[1] != "frazernash" {
		t.Errorf("hyphen variant: %v", got)
	}
}

type countSource struct{ jobs int }

func (c countSource) Host() string { return "fake.example" }
func (c countSource) Fetch(context.Context, string, string) (source.Result, error) {
	if c.jobs < 0 {
		return source.Result{Status: source.StatusNotFound}, nil
	}
	return source.Result{Status: source.StatusOK, Jobs: make([]source.RawJob, c.jobs)}, nil
}

func TestProbePicksTheBoardWithMostJobs(t *testing.T) {
	d := Discoverer{Sources: source.Registry{
		"greenhouse": countSource{-1}, "lever": countSource{0}, "ashby": countSource{3},
		"workable": countSource{-1}, "recruitee": countSource{5}, "teamtailor": countSource{-1}, "personio": countSource{62},
	}}
	got, err := d.Discover(context.Background(), "personio.example")
	if err != nil || got.ATS != "personio" || got.Jobs != 62 || !got.Guessed {
		t.Fatalf("got %+v, %v", got, err)
	}
	if got, err := d.Discover(context.Background(), "personio"); err != nil || got.Guessed {
		t.Fatalf("a bare slug is not a guess: %+v %v", got, err)
	}
}
