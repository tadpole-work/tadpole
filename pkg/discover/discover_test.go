package discover

import (
	"context"
	"errors"
	"testing"

	"tadpole.work/tadpole/pkg/source"
)

func TestFromURL(t *testing.T) {
	for in, want := range map[string]Board{
		"https://boards.greenhouse.io/anthropic":                                                     {"greenhouse", "anthropic"},
		"https://job-boards.greenhouse.io/janestreet/jobs/123":                                       {"greenhouse", "janestreet"},
		"https://boards.greenhouse.io/embed/job_board?for=stripe":                                    {"greenhouse", "stripe"},
		"https://boards-api.greenhouse.io/v1/boards/airbnb/jobs":                                     {"greenhouse", "airbnb"},
		"https://jobs.lever.co/palantir/abc-123":                                                     {"lever", "palantir"},
		"https://jobs.ashbyhq.com/openai":                                                            {"ashby", "openai"},
		"https://blackrock.wd1.myworkdayjobs.com/en-US/BlackRock_Professional":                       {"workday", "blackrock/wd1/BlackRock_Professional"},
		"https://citi.wd5.myworkdayjobs.com/2/job/London/Analyst_123":                                {"workday", "citi/wd5/2"},
		"https://apply.workable.com/huggingface/j/ABC123/":                                           {"workable", "huggingface"},
		"https://jobs.smartrecruiters.com/Experian/744000167019879-analyst":                          {"smartrecruiters", "Experian"},
		"https://careers.smartrecruiters.com/Ubisoft2":                                               {"smartrecruiters", "Ubisoft2"},
		"https://lunar.teamtailor.com/jobs/123-designer":                                             {"teamtailor", "lunar"},
		"https://bunq.recruitee.com/api/offers/":                                                     {"recruitee", "bunq"},
		"https://clark.jobs.personio.com/job/2894252":                                                {"personio", "clark"},
		"https://1komma5grad.jobs.personio.de":                                                       {"personio", "1komma5grad"},
		"https://careers-hrblock.icims.com/jobs/84032/client-services/job?in_iframe=1":               {"icims", "careers-hrblock"},
		"https://uscareers-acme.icims.com/jobs/search?pr=0":                                          {"icims", "uscareers-acme"},
		"https://eeho.fa.us2.oraclecloud.com/hcmUI/CandidateExperience/en/sites/CX_45001/job/333295": {"oracle", "eeho.fa.us2.oraclecloud.com/CX_45001"},
		"https://jobs.apple.com/en-gb/search?team=internships-STDNT-INTRN":                           {"apple", "apple"},
		"https://www.apple.com/careers/uk/":                                                          {"apple", "apple"},
		"https://www.amazon.jobs/en/jobs/10629362/2027-software-dev-engineer-intern":                 {"amazon", "amazon"},
		"https://amazon.jobs/en/search?base_query=intern":                                            {"amazon", "amazon"},
		"https://www.amazon.com/jobs":                                                                {"amazon", "amazon"},
		"https://abc.fa.em2.oraclecloud.com/hcmUI/CandidateExperience/en/sites/CX_1":                 {"oracle", "abc.fa.em2.oraclecloud.com/CX_1"},
		"https://abc.fa.em2.oraclecloud.com/hcmRestApi/resources/latest/recruitingCEJobRequisitions?finder=findReqs;siteNumber=CX_2,limit=25": {"oracle", "abc.fa.em2.oraclecloud.com/CX_2"},
	} {
		got, ok := FromURL(in)
		if !ok || got != want {
			t.Errorf("FromURL(%q) = %+v, %v; want %+v", in, got, ok, want)
		}
	}
	for _, in := range []string{"https://example.com/careers", "not a url", "https://boards.greenhouse.io/", "https://www.teamtailor.com/en",
		"https://apply.workable.com/api/v1/widget", "https://app.recruitee.com/", "https://www.icims.com/products", "https://community.icims.com/",
		"https://www.oracle.com/careers/", "https://abc.fa.em2.oraclecloud.com/hcmUI/faces/FuseWelcome"} {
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
		<img src="https://images.teamtailor-cdn.com/a.jpg">
		<iframe src="https://careers-acme.icims.com/jobs/intro?in_iframe=1"></iframe>
		<a href="https://acme.fa.us6.oraclecloud.com/hcmUI/CandidateExperience/en/sites/CX_3/requisitions">all jobs</a>
		<link href="https://rmkcdn.successfactors.com/ddb0cf13/a.css">`)
	got := BoardsIn(page, "Jobs.Example.com")
	want := []Board{{"recruitee", "bunq"}, {"greenhouse", "monzo"}, {"ashby", "notion"}, {"icims", "careers-acme"},
		{"oracle", "acme.fa.us6.oraclecloud.com/CX_3"}, {"successfactors", "jobs.example.com"}, {"teamtailor", "jobs.example.com"}}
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

func TestFromURLPlatforms(t *testing.T) {
	for in, want := range map[string]Board{
		"https://hsbc.eightfold.ai/careers?domain=hsbc.com&hl=en-GB":                                                                                 {"eightfold", "hsbc.eightfold.ai/hsbc.com"},
		"https://recruitmentservices.applicationtrack.com/vx/lang-en-GB/mobile-0/appcentre-a36/brand-7/candidate/jobboard/vacancy/3":                 {"oleeo", "recruitmentservices.applicationtrack.com/a36/7/3"},
		"https://fco.tal.net/vx/lang-en-GB/mobile-0/appcentre-1/brand-2/candidate/jobboard/vacancy/1/adv/":                                           {"oleeo", "fco.tal.net/1/2/1"},
		"https://recruitmentservices.applicationtrack.com/vx/lang-en-GB/mobile-0/appcentre-a36/brand-7/xf-8dddb9643cf8/candidate/jobboard/vacancy/3": {"oleeo", "recruitmentservices.applicationtrack.com/a36/7/3"},
		"https://bloomberg.avature.net/careers/SearchJobs":                                                                                           {"avature", "bloomberg.avature.net/careers"},
		"https://acme.avature.net/en_US/Graduates/JobDetail/Analyst/123":                                                                             {"avature", "acme.avature.net/Graduates"},
	} {
		got, ok := FromURL(in)
		if !ok || got != want {
			t.Errorf("FromURL(%q) = %+v, %v; want %+v", in, got, ok, want)
		}
	}
	for _, in := range []string{"https://hsbc.eightfold.ai/careers?hl=en-GB", "https://fco.tal.net/vx/lang-en-GB/mobile-0/brand-1/candidate/jobboard/event/1", "https://www.avature.net/"} {
		if got, ok := FromURL(in); ok {
			t.Errorf("FromURL(%q) = %+v, want no match", in, got)
		}
	}
}

func TestBoardsInPlatforms(t *testing.T) {
	for _, tc := range []struct {
		page, host string
		want       Board
	}{
		{`<link href="https://static.vscdn.net/fonts/css/eightfold-font-base.css"><script>{"hide_eightfold_branding": true, "domain": "hsbc.com"}</script>`, "hsbc.eightfold.ai", Board{"eightfold", "hsbc.eightfold.ai/hsbc.com"}},
		{`<a href="https://fco.tal.net/vx/lang-en-GB/mobile-0/appcentre-1/brand-2/candidate/jobboard/vacancy/1/adv/">Vacancies</a>`, "www.gov.uk", Board{"oleeo", "fco.tal.net/1/2/1"}},
		{`<script>var phApp = phApp || {"widgetApiEndpoint":"https://careers.example.com/widgets"}; phApp.ddo = {}; x = {"baseUrl":"https://careers.example.com/us/en/"}</script><link href="https://cdn.phenompeople.com/x.css">`, "careers.example.com", Board{"phenom", "careers.example.com/us/en"}},
	} {
		got := BoardsIn([]byte(tc.page), tc.host)
		if len(got) == 0 || got[len(got)-1] != tc.want {
			t.Errorf("BoardsIn(%s) = %+v, want %+v", tc.host, got, tc.want)
		}
	}
}
