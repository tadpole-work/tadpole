package ui

import (
	"context"
	"crypto/subtle"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"tadpole.work/tadpole/internal/apply"
	"tadpole.work/tadpole/internal/discover"
	"tadpole.work/tadpole/internal/normalize"
	"tadpole.work/tadpole/internal/store"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static/*
var staticFS embed.FS

const (
	sessionCookie = "tadpole_session"
	toolTimeout   = 10 * time.Second
	recentRuns    = 20
)

type Server struct {
	Store      *store.Store
	Port       int
	LoginToken string
	Session    string
	CSRF       string
	Discover   func(ctx context.Context, input string) (discover.Found, error)
	StartCrawl func(runID string, companyIDs []string) error
	NewRunID   func() string
	Log        *slog.Logger
	Home       string
	Apply      *apply.Service
	DailyCap   int
	WorkerOn   bool

	pages map[string]*template.Template
}

var funcs = template.FuncMap{
	"day": func(t *time.Time) string {
		if t == nil {
			return "-"
		}
		return t.Format("2006-01-02")
	},
	"join":       strings.Join,
	"age":        age,
	"money":      shortSalary,
	"label":      label,
	"statusChip": statusChip,
	"salary": func(s *store.Salary) string {
		if s.MinMinor == s.MaxMinor {
			return fmt.Sprintf("%s %d per %s", s.Currency, s.MinMinor/100, s.Period)
		}
		return fmt.Sprintf("%s %d–%d per %s", s.Currency, s.MinMinor/100, s.MaxMinor/100, s.Period)
	},
}

func (s *Server) Handler() (http.Handler, error) {
	s.pages = map[string]*template.Template{}
	for page, files := range map[string][]string{
		"jobs":         {"layout.html", "mascot.html", "jobs.html", "job.html"},
		"companies":    {"layout.html", "mascot.html", "companies.html"},
		"crawls":       {"layout.html", "mascot.html", "crawls.html"},
		"applications": {"layout.html", "mascot.html", "applications.html"},
		"denied":       {"denied.html", "mascot.html"},
	} {
		paths := make([]string, len(files))
		for i, f := range files {
			paths[i] = "templates/" + f
		}
		t, err := template.New(page).Funcs(funcs).ParseFS(templateFS, paths...)
		if err != nil {
			return nil, err
		}
		s.pages[page] = t
	}
	static, err := fs.Sub(staticFS, "static")
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	mux.HandleFunc("GET /{$}", s.jobsPage)
	mux.HandleFunc("GET /jobs", s.jobRows)
	mux.HandleFunc("GET /jobs/{id}", s.jobDetail)
	mux.HandleFunc("GET /companies", s.companiesPage)
	mux.HandleFunc("POST /companies", s.addCompany)
	mux.HandleFunc("GET /crawls", s.crawlsPage)
	mux.HandleFunc("POST /crawls", s.startCrawl)
	mux.HandleFunc("GET /crawls/{id}", s.crawlRow)
	mux.HandleFunc("GET /applications", s.applicationsPage)
	mux.HandleFunc("POST /applications/{id}/approve", s.approveApplication)
	mux.HandleFunc("POST /applications/{id}/discard", s.discardApplication)
	mux.HandleFunc("POST /applications/{id}/resolve", s.resolveApplication)
	mux.HandleFunc("GET /applications/{id}/{file}", s.applicationArtifact)
	return s.guard(mux), nil
}

func (s *Server) allowedHost(host string) bool {
	return host == fmt.Sprintf("127.0.0.1:%d", s.Port) || host == fmt.Sprintf("localhost:%d", s.Port)
}

func equal(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self'; frame-ancestors 'none'; form-action 'self'")
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		if !s.allowedHost(r.Host) {
			http.Error(w, "unexpected Host header", http.StatusMisdirectedRequest)
			return
		}
		if token := r.URL.Query().Get("t"); token != "" {
			if !equal(token, s.LoginToken) {
				s.deny(w)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: s.Session, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			http.Redirect(w, r, r.URL.Path, http.StatusSeeOther)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/static/") {
			next.ServeHTTP(w, r)
			return
		}
		if c, err := r.Cookie(sessionCookie); err != nil || !equal(c.Value, s.Session) {
			s.deny(w)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if r.Header.Get("Origin") != "http://"+r.Host || !equal(r.Header.Get("X-CSRF-Token"), s.CSRF) {
				http.Error(w, "cross-site request refused", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) deny(w http.ResponseWriter) {
	w.WriteHeader(http.StatusUnauthorized)
	s.render(w, "denied", "denied", nil)
}

func (s *Server) render(w http.ResponseWriter, page, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.pages[page].ExecuteTemplate(w, name, data); err != nil {
		s.Log.Error("render", "page", page, "template", name, "err", err)
	}
}

type layout struct {
	Title       string
	Page        string
	CSRF        string
	Host        string
	Query       string
	Waiting     int
	WaitingText string
	DailyCap    int
	WorkerOn    bool
}

func (s *Server) layout(ctx context.Context, title, page string) layout {
	l := layout{Title: title, Page: page, CSRF: s.CSRF, Host: fmt.Sprintf("127.0.0.1:%d", s.Port), DailyCap: s.DailyCap, WorkerOn: s.WorkerOn}
	waiting, err := s.Store.ListApplications(ctx, []store.AppState{store.AwaitingApproval}, 100)
	if err == nil {
		l.Waiting = len(waiting)
		l.WaitingText = countLabel(l.Waiting, "application", "applications")
	}
	return l
}

type jobFilters struct {
	Query, Location, Country, Seniority, Since string
	Remote                                     bool
}

type jobsData struct {
	layout
	Filters     jobFilters
	Seniorities []string
	Windows     []string
	Jobs        []store.JobSummary
	Error       string
}

var (
	seniorities = []string{"intern", "entry", "senior", "lead", "unspecified"}
	windows     = map[string]time.Duration{"24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour, "30d": 30 * 24 * time.Hour}
)

func (s *Server) searchFromRequest(r *http.Request) (jobsData, store.SearchParams) {
	q := r.URL.Query()
	f := jobFilters{Query: q.Get("q"), Location: q.Get("loc"), Country: strings.ToUpper(strings.TrimSpace(q.Get("country"))),
		Seniority: q.Get("seniority"), Since: q.Get("since"), Remote: q.Get("remote") == "1"}
	d := jobsData{layout: s.layout(r.Context(), "Jobs", "jobs"), Filters: f, Seniorities: seniorities, Windows: []string{"24h", "7d", "30d"}}
	d.Query = f.Query
	p := store.SearchParams{Query: f.Query, RemoteOnly: f.Remote, Limit: 50}
	if f.Country != "" {
		p.Countries = []string{f.Country}
	}
	if f.Seniority != "" {
		p.Seniorities = []string{f.Seniority}
	}
	if d, ok := windows[f.Since]; ok {
		t := time.Now().Add(-d)
		p.PostedSince = &t
	}
	if f.Location != "" {
		loc := normalize.ParseLocations([]string{f.Location})
		if len(loc.PlaceIDs) == 0 {
			d.Error = fmt.Sprintf("Unknown location %q. Try a major city, or filter by country.", f.Location)
			return d, p
		}
		p.PlaceIDs = loc.PlaceIDs
	}
	return d, p
}

func (s *Server) search(r *http.Request) jobsData {
	d, p := s.searchFromRequest(r)
	if d.Error != "" {
		return d
	}
	jobs, err := s.Store.SearchJobs(r.Context(), p)
	if err != nil {
		d.Error = err.Error()
	}
	d.Jobs = jobs
	return d
}

func (s *Server) jobsPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, "jobs", "layout", s.search(r))
}

func (s *Server) jobRows(w http.ResponseWriter, r *http.Request) {
	s.render(w, "jobs", "rows", s.search(r))
}

type jobDetail struct {
	store.JobDetail
	FirstSeenAtPtr *time.Time
}

func (s *Server) jobDetail(w http.ResponseWriter, r *http.Request) {
	j, err := s.Store.GetJob(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.render(w, "jobs", "job", jobDetail{JobDetail: j, FirstSeenAtPtr: &j.FirstSeenAt})
}

type companiesData struct {
	layout
	Companies []store.Company
	Error     string
	Message   string
}

func (s *Server) companies(ctx context.Context, d companiesData) companiesData {
	all, err := s.Store.ListCompanies(ctx)
	if err != nil {
		d.Error = err.Error()
	}
	d.Companies = all
	return d
}

func (s *Server) companiesPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, "companies", "layout", s.companies(r.Context(), companiesData{layout: s.layout(r.Context(), "Employers", "companies")}))
}

func (s *Server) addCompany(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), toolTimeout)
	defer cancel()
	d := companiesData{layout: s.layout(ctx, "Employers", "companies")}
	found, err := s.Discover(ctx, r.FormValue("source"))
	switch {
	case err != nil:
		d.Error = err.Error()
	default:
		name := strings.TrimSpace(r.FormValue("name"))
		if name == "" {
			name = found.BoardSlug
		}
		added, err := s.Store.AddCompanies(ctx, []store.Seed{{Name: name, ATS: found.ATS, BoardSlug: found.BoardSlug}})
		switch {
		case err != nil:
			d.Error = err.Error()
		case added == 0:
			d.Message = fmt.Sprintf("%s (%s) is already tracked.", found.BoardSlug, found.ATS)
		default:
			d.Message = fmt.Sprintf("Added %s: %s board with %d open postings. Crawl it from the Crawls page.", name, found.ATS, found.Jobs)
		}
	}
	s.render(w, "companies", "companies", s.companies(r.Context(), d))
}

type runView struct {
	store.Run
	Started  string
	Running  bool
	Starting bool
}

func viewRun(r store.Run) runView {
	return runView{Run: r, Started: r.StartedAt.Local().Format("2006-01-02 15:04"), Running: r.FinishedAt == nil}
}

type crawlsData struct {
	layout
	Runs  []runView
	Error string
}

func (s *Server) crawlsPage(w http.ResponseWriter, r *http.Request) {
	d := crawlsData{layout: s.layout(r.Context(), "Crawls", "crawls")}
	runs, err := s.Store.RecentRuns(r.Context(), recentRuns)
	if err != nil {
		d.Error = err.Error()
	}
	for _, run := range runs {
		d.Runs = append(d.Runs, viewRun(run))
	}
	s.render(w, "crawls", "layout", d)
}

func (s *Server) startCrawl(w http.ResponseWriter, r *http.Request) {
	id := s.NewRunID()
	if err := s.StartCrawl(id, nil); err != nil {
		http.Error(w, "could not start the crawl: "+err.Error(), http.StatusInternalServerError)
		return
	}
	s.render(w, "crawls", "run", runView{Run: store.Run{RunTotals: store.RunTotals{ID: id}, Trigger: "manual"},
		Started: time.Now().Format("2006-01-02 15:04"), Running: true, Starting: true})
}

func (s *Server) crawlRow(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	run, err := s.Store.GetRun(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		s.render(w, "crawls", "run", runView{Run: store.Run{RunTotals: store.RunTotals{ID: id}, Trigger: "manual"},
			Started: "-", Running: true, Starting: true})
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.render(w, "crawls", "run", viewRun(run))
}
