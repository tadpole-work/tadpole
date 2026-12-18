package discover

import (
	"context"
	"errors"
	"strings"
	"testing"

	"tadpole.work/tadpole/pkg/source"
)

type ownedSource struct {
	jobs  int
	owner source.Owner
	err   error
}

func (o ownedSource) Host() string { return "fake.example" }
func (o ownedSource) Fetch(context.Context, string, string) (source.Result, error) {
	if o.jobs < 0 {
		return source.Result{Status: source.StatusNotFound}, nil
	}
	return source.Result{Status: source.StatusOK, Jobs: make([]source.RawJob, o.jobs)}, nil
}
func (o ownedSource) Owner(context.Context, string) (source.Owner, error) { return o.owner, o.err }

func TestGuessedBoardMustBelongToTheEmployer(t *testing.T) {
	ctx := context.Background()
	none := ownedSource{jobs: -1}
	registry := func(recruitee, personio, workable ownedSource) source.Registry {
		return source.Registry{source.GenericATS: genericFake{}, "greenhouse": none, "lever": none, "ashby": none,
			"workable": workable, "recruitee": recruitee, "teamtailor": none, "personio": personio}
	}

	gorin := ownedSource{jobs: 8, owner: source.Owner{Name: "Gorin Systems", Hosts: []string{"careers.gorinsystems.com"}}}
	_, err := (Discoverer{Sources: registry(gorin, none, none)}).Discover(ctx, "https://www.gs.com/careers")
	if !errors.Is(err, ErrNotFound) || !strings.Contains(err.Error(), "Gorin Systems") || !strings.Contains(err.Error(), "gs.com") {
		t.Fatalf("Goldman Sachs must not get Gorin Systems' board: %v", err)
	}

	blank := ownedSource{jobs: 3, owner: source.Owner{Name: "Jobs at ", Hosts: []string{"assets.cdn.personio.de", "s3.amazonaws.com"}}}
	if _, err := (Discoverer{Sources: registry(none, blank, none)}).Discover(ctx, "https://www.amazon.co.uk/careers"); !errors.Is(err, ErrNotFound) || !strings.Contains(err.Error(), "an unnamed employer") {
		t.Fatalf("an unnamed Personio demo board must not match Amazon: %v", err)
	}

	broken := ownedSource{jobs: 3, err: errors.New("HTTP 503")}
	if _, err := (Discoverer{Sources: registry(none, broken, none)}).Discover(ctx, "https://acme.example/careers"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a board whose owner cannot be checked must not be returned: %v", err)
	}

	commonAI := ownedSource{jobs: 15, owner: source.Owner{Name: "CommonAI C.I.C.", Hosts: []string{"commonai.org"}}}
	got, err := (Discoverer{Sources: registry(none, gorin, commonAI)}).Discover(ctx, "https://commonai.org/careers")
	if err != nil || got.ATS != "workable" || !got.Guessed {
		t.Fatalf("matching website: %+v, %v", got, err)
	}

	byName := ownedSource{jobs: 2, owner: source.Owner{Name: "Palantir Technologies"}}
	got, err = (Discoverer{Sources: registry(gorin, none, byName)}).Discover(ctx, "https://www.palantir.com/careers/")
	if err != nil || got.ATS != "workable" || got.Jobs != 2 {
		t.Fatalf("a smaller board run by the employer should win over a bigger one that is not: %+v, %v", got, err)
	}
}

func TestOwnerMatches(t *testing.T) {
	cases := []struct {
		owner source.Owner
		host  string
		want  bool
	}{
		{source.Owner{Name: "OpenAI Jobs"}, "openai.com", true},
		{source.Owner{Name: "Jobs at Stripe"}, "stripe.com", true},
		{source.Owner{Name: "Goldman"}, "careers.goldmansachs.com", true},
		{source.Owner{Hosts: []string{"www.acme.co.uk"}}, "jobs.acme.co.uk", true},
		{source.Owner{Name: "Gorin Systems"}, "gs.com", false},
		{source.Owner{Name: "Kings College"}, "gs.com", false},
		{source.Owner{Name: "Amazonia Tours", Hosts: []string{"amazonaws.com"}}, "amazon.jobs", false},
		{source.Owner{Name: "Teamtailor"}, "acme.com", false},
		{source.Owner{}, "acme.com", false},
	}
	for _, c := range cases {
		if got := ownerMatches(c.owner, c.host); got != c.want {
			t.Errorf("ownerMatches(%+v, %q) = %v, want %v", c.owner, c.host, got, c.want)
		}
	}
}

func TestIdentify(t *testing.T) {
	ctx := context.Background()
	board := Board{ATS: "ashby", BoardSlug: "acme-ai"}
	for _, tc := range []struct {
		name  string
		src   source.Source
		want  Employer
		error bool
	}{
		{"name and own site", ownedSource{owner: source.Owner{Name: "  Acme \n AI ", Hosts: []string{"www.linkedin.com", "jobs.ashbyhq.com", "careers.acme.ai", "acme.ai"}}},
			Employer{Name: "Acme AI", Domain: "acme.ai"}, false},
		{"site the employer set", ownedSource{owner: source.Owner{Name: "31st Union", Site: "www.thirtyfirstunion.com", Hosts: []string{"31stunion.com"}}},
			Employer{Name: "31st Union", Domain: "thirtyfirstunion.com"}, false},
		{"site is the hiring platform", ownedSource{owner: source.Owner{Name: "Joko", Site: "www.ashbyhq.com", Hosts: []string{"jobs.ashbyhq.com", "joko.com"}}},
			Employer{Name: "Joko", Domain: "joko.com"}, false},
		{"no site that matches the name", ownedSource{owner: source.Owner{Name: "Acme AI", Hosts: []string{"twitter.com", "gorin.com"}}},
			Employer{Name: "Acme AI"}, false},
		{"only filler words", ownedSource{owner: source.Owner{Name: "Careers", Hosts: []string{"careers.example.com"}}}, Employer{}, false},
		{"platform cannot say", genericFake{}, Employer{}, false},
		{"lookup fails", ownedSource{err: errors.New("HTTP 500")}, Employer{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Identify(ctx, source.Registry{"ashby": tc.src}, board)
			if (err != nil) != tc.error || got != tc.want {
				t.Fatalf("got %+v, %v; want %+v (error %v)", got, err, tc.want, tc.error)
			}
		})
	}
}
