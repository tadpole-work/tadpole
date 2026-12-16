package ui

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"tadpole.work/tadpole/internal/apply"
	"tadpole.work/tadpole/pkg/discover"
	"tadpole.work/tadpole/pkg/normalize"
	"tadpole.work/tadpole/pkg/store"
)

const host = "127.0.0.1:7777"

func newTestServer(t *testing.T) (http.Handler, *[]string) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "tadpole.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.AddCompanies(ctx, []store.Seed{{Name: "Acme", ATS: "greenhouse", BoardSlug: "acme"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateRun(ctx, "seed", "manual"); err != nil {
		t.Fatal(err)
	}
	evil := normalize.Job{ExternalID: "x", Title: `<script>alert(1)</script> Engineer`, ApplyURL: "https://jobs.example/x",
		DescriptionMD: `<img src=x onerror=alert(1)>`, WorkMode: "onsite", RuleType: "not_early_careers",
		RuleTypeConfidence: 0.9, Seniority: "unspecified", DedupKey: "x", ContentHash: "x"}
	if _, err := st.RecordCrawl(ctx, store.CrawlOutcome{RunID: "seed", CompanyID: store.CompanyID("greenhouse", "acme"),
		Status: "ok", ListedExternalIDs: []string{"x"}, Jobs: []normalize.Job{evil}}); err != nil {
		t.Fatal(err)
	}
	var started []string
	s := &Server{Store: st, Port: 7777, LoginToken: "login", Session: "session", CSRF: "csrf",
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), NewRunID: func() string { return "r_ui" },
		StartCrawl: func(id string, _ []string) error { started = append(started, id); return nil },
		Discover: func(context.Context, string) (discover.Found, error) {
			return discover.Found{Board: discover.Board{ATS: "ashby", BoardSlug: "newco"}, Jobs: 3}, nil
		}}
	h, err := s.Handler()
	if err != nil {
		t.Fatal(err)
	}
	return h, &started
}

type request struct {
	method, path, host, cookie, origin, csrf string
	form                                     url.Values
}

func do(h http.Handler, r request) *httptest.ResponseRecorder {
	var body io.Reader
	if r.form != nil {
		body = strings.NewReader(r.form.Encode())
	}
	req := httptest.NewRequest(r.method, "http://"+host+r.path, body)
	req.Host = r.host
	if r.form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if r.cookie != "" {
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: r.cookie})
	}
	if r.origin != "" {
		req.Header.Set("Origin", r.origin)
	}
	if r.csrf != "" {
		req.Header.Set("X-CSRF-Token", r.csrf)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestGuard(t *testing.T) {
	h, started := newTestServer(t)
	for name, tc := range map[string]struct {
		req  request
		want int
	}{
		"DNS rebinding host":  {request{method: "GET", path: "/", host: "evil.example:7777", cookie: "session"}, http.StatusMisdirectedRequest},
		"no session":          {request{method: "GET", path: "/", host: host}, http.StatusUnauthorized},
		"wrong login token":   {request{method: "GET", path: "/?t=guess", host: host}, http.StatusUnauthorized},
		"login token":         {request{method: "GET", path: "/?t=login", host: host}, http.StatusSeeOther},
		"session":             {request{method: "GET", path: "/", host: host, cookie: "session"}, http.StatusOK},
		"static without auth": {request{method: "GET", path: "/static/ui.css", host: host}, http.StatusOK},
		"post without origin": {request{method: "POST", path: "/crawls", host: host, cookie: "session", csrf: "csrf"}, http.StatusForbidden},
		"post cross origin":   {request{method: "POST", path: "/crawls", host: host, cookie: "session", origin: "https://evil.example", csrf: "csrf"}, http.StatusForbidden},
		"post without csrf":   {request{method: "POST", path: "/crawls", host: host, cookie: "session", origin: "http://" + host}, http.StatusForbidden},
		"valid post":          {request{method: "POST", path: "/crawls", host: host, cookie: "session", origin: "http://" + host, csrf: "csrf"}, http.StatusOK},
	} {
		t.Run(name, func(t *testing.T) {
			if got := do(h, tc.req).Code; got != tc.want {
				t.Fatalf("got %d, want %d", got, tc.want)
			}
		})
	}
	if len(*started) != 1 {
		t.Fatalf("crawls started: %v", *started)
	}
	login := do(h, request{method: "GET", path: "/?t=login", host: host})
	if c := login.Result().Cookies(); len(c) != 1 || !c[0].HttpOnly || c[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("session cookie: %+v", c)
	}
}

func TestCrawledTextIsEscaped(t *testing.T) {
	h, _ := newTestServer(t)
	page := do(h, request{method: "GET", path: "/", host: host, cookie: "session"}).Body.String()
	if strings.Contains(page, "<script>alert") || !strings.Contains(page, "&lt;script&gt;") {
		t.Fatal("job title was not escaped")
	}
	id := store.JobID(store.CompanyID("greenhouse", "acme"), "x")
	detail := do(h, request{method: "GET", path: "/jobs/" + id, host: host, cookie: "session"}).Body.String()
	if strings.Contains(detail, "<img") {
		t.Fatalf("description was not escaped: %s", detail)
	}
}

func TestAddCompanyFromTheForm(t *testing.T) {
	h, _ := newTestServer(t)
	rec := do(h, request{method: "POST", path: "/companies", host: host, cookie: "session", origin: "http://" + host,
		csrf: "csrf", form: url.Values{"source": {"https://jobs.ashbyhq.com/newco"}}})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Added newco") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestApprovalNeedsTheUsersConsentAnswers(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(home, "tadpole.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.AddCompanies(ctx, []store.Seed{{Name: "Acme", ATS: "greenhouse", BoardSlug: "acme"}}); err != nil {
		t.Fatal(err)
	}
	company := store.CompanyID("greenhouse", "acme")
	_ = st.CreateRun(ctx, "seed", "manual")
	if _, err := st.RecordCrawl(ctx, store.CrawlOutcome{RunID: "seed", CompanyID: company, Status: "ok", ListedExternalIDs: []string{"1"},
		Jobs: []normalize.Job{{ExternalID: "1", Title: "Engineer", ApplyURL: "https://job-boards.greenhouse.io/acme/jobs/1",
			WorkMode: "onsite", RuleType: "not_early_careers", RuleTypeConfidence: 0.9, Seniority: "unspecified", DedupKey: "1", ContentHash: "1"}}}); err != nil {
		t.Fatal(err)
	}
	form := apply.Form{ATS: "greenhouse", URL: "https://job-boards.greenhouse.io/acme/jobs/1", Fields: []apply.Field{
		{Key: "why", Label: "Why us?", Type: "textarea", Kind: apply.KindCustom},
		{Key: "arb", Label: "Agreement to Arbitrate", Type: "select", Options: []string{"I agree"}, Required: true, Kind: apply.KindConsent},
	}}
	schema, _ := json.Marshal(form)
	if err := st.CreateApplication(ctx, store.NewApplication{ID: "a1", JobID: store.JobID(company, "1"), ATS: "greenhouse",
		ApplyURL: form.URL, FormSchema: schema, SchemaHash: form.Hash()}); err != nil {
		t.Fatal(err)
	}
	if err := st.QueueApplication(ctx, "a1", map[string]any{"why": "<b>bold</b>"}); err != nil {
		t.Fatal(err)
	}
	s := &Server{Store: st, Home: home, Apply: &apply.Service{Store: st}, Port: 7777, LoginToken: "login", Session: "session", CSRF: "csrf",
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	h, err := s.Handler()
	if err != nil {
		t.Fatal(err)
	}
	post := func(path string, form url.Values) string {
		return do(h, request{method: "POST", path: path, host: host, cookie: "session", origin: "http://" + host, csrf: "csrf", form: form}).Body.String()
	}
	page := do(h, request{method: "GET", path: "/applications", host: host, cookie: "session"}).Body.String()
	if !strings.Contains(page, "Waiting for you") || strings.Contains(page, "<b>bold</b>") {
		t.Fatal("the queue should list the application with its answers escaped")
	}
	if body := post("/applications/a1/approve", url.Values{}); !strings.Contains(body, "Not done") {
		t.Fatalf("approving without the consent answer should be refused: %s", body)
	}
	post("/applications/a1/approve", url.Values{"consent:arb": {"I agree"}})
	if a, _ := st.GetApplication(ctx, "a1"); a.State != store.Approved || a.Consents["arb"] != "I agree" {
		t.Fatalf("after approval: %s %v", a.State, a.Consents)
	}
	if code := do(h, request{method: "GET", path: "/applications/a1/payload.json", host: host, cookie: "session"}).Code; code != http.StatusNotFound {
		t.Fatalf("only screenshots are served, got %d", code)
	}
}

func TestApprovalGroupsFieldsBySource(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(home, "tadpole.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.AddCompanies(ctx, []store.Seed{{Name: "Acme", ATS: "greenhouse", BoardSlug: "acme"}}); err != nil {
		t.Fatal(err)
	}
	company := store.CompanyID("greenhouse", "acme")
	_ = st.CreateRun(ctx, "seed", "manual")
	if _, err := st.RecordCrawl(ctx, store.CrawlOutcome{RunID: "seed", CompanyID: company, Status: "ok", ListedExternalIDs: []string{"1"},
		Jobs: []normalize.Job{{ExternalID: "1", Title: "Engineer", ApplyURL: "https://job-boards.greenhouse.io/acme/jobs/1",
			WorkMode: "onsite", RuleType: "not_early_careers", RuleTypeConfidence: 0.9, Seniority: "unspecified", DedupKey: "1", ContentHash: "1"}}}); err != nil {
		t.Fatal(err)
	}
	form := apply.Form{ATS: "greenhouse", URL: "https://job-boards.greenhouse.io/acme/jobs/1", Fields: []apply.Field{
		{Key: "name", Label: "Full name", Type: "text", Kind: apply.KindStandard, Profile: "name"},
		{Key: "resume", Label: "Resume", Type: "file", Kind: apply.KindFile},
		{Key: "why", Label: "Why us?", Type: "textarea", Kind: apply.KindCustom},
		{Key: "arb", Label: "Agreement to Arbitrate", Type: "select", Options: []string{"I agree"}, Required: true, Kind: apply.KindConsent},
	}}
	schema, _ := json.Marshal(form)
	if err := st.CreateApplication(ctx, store.NewApplication{ID: "a1", JobID: store.JobID(company, "1"), ATS: "greenhouse",
		ApplyURL: form.URL, FormSchema: schema, SchemaHash: form.Hash()}); err != nil {
		t.Fatal(err)
	}
	if err := st.QueueApplication(ctx, "a1", map[string]any{"why": "I admire the work", "name": "Jane Doe", "resume": "jane.pdf"}); err != nil {
		t.Fatal(err)
	}
	s := &Server{Store: st, Home: home, Apply: &apply.Service{Store: st}, Port: 7777, LoginToken: "login", Session: "session", CSRF: "csrf",
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	h, err := s.Handler()
	if err != nil {
		t.Fatal(err)
	}
	page := do(h, request{method: "GET", path: "/applications", host: host, cookie: "session"}).Body.String()
	for _, want := range []string{"Needs your answer", "Answers drafted for you", "I admire the work", "2 fields filled from your CV", "Approve and send"} {
		if !strings.Contains(page, want) {
			t.Fatalf("approval card is missing %q", want)
		}
	}
	legalAt := strings.Index(page, "Needs your answer")
	draftedAt := strings.Index(page, "Answers drafted for you")
	autofillAt := strings.Index(page, "fields filled from your CV")
	if legalAt >= draftedAt || draftedAt >= autofillAt {
		t.Fatalf("sections out of order: legal=%d drafted=%d autofill=%d", legalAt, draftedAt, autofillAt)
	}
}
