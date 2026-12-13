package bench

import (
	"encoding/json"
	"fmt"
	"html"
	"math"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"time"
)

type ServerConfig struct {
	JobsPerBoard  int
	LatencyP50    time.Duration
	LatencyP99    time.Duration
	ErrorRate     float64
	ThrottleRate  float64
	ThrottleAfter time.Duration
	Seed          uint64
}

const zScoreP99 = 2.326

var benchTitles = []string{
	"Software Engineer", "Senior Backend Engineer", "Data Scientist", "Software Engineering Intern",
	"Graduate Analyst", "Product Manager", "Quantitative Researcher", "Site Reliability Engineer",
}

var benchCities = []string{"London", "New York, NY", "Manchester", "San Francisco, CA", "Remote (UK)", "Dublin"}

type fakeGreenhouse struct {
	cfg    ServerConfig
	mu     sync.Mutex
	rng    *rand.Rand
	boards sync.Map
}

func NewGreenhouseServer(cfg ServerConfig) *httptest.Server {
	f := &fakeGreenhouse{cfg: cfg, rng: rand.New(rand.NewPCG(cfg.Seed, cfg.Seed^0x9e3779b97f4a7c15))}
	return httptest.NewServer(http.HandlerFunc(f.serve))
}

func (f *fakeGreenhouse) serve(w http.ResponseWriter, r *http.Request) {
	delay, roll := f.draw()
	time.Sleep(delay)
	switch {
	case roll < f.cfg.ThrottleRate:
		w.Header().Set("Retry-After", strconv.Itoa(int(f.cfg.ThrottleAfter.Seconds())))
		w.WriteHeader(http.StatusTooManyRequests)
		return
	case roll < f.cfg.ThrottleRate+f.cfg.ErrorRate:
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	slug, ok := boardSlug(r.URL.Path)
	if !ok {
		http.NotFound(w, r)
		return
	}
	body, etag := f.board(slug)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("ETag", etag)
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body)
}

func (f *fakeGreenhouse) draw() (time.Duration, float64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	sigma := math.Log(float64(f.cfg.LatencyP99)/float64(f.cfg.LatencyP50)) / zScoreP99
	delay := time.Duration(float64(f.cfg.LatencyP50) * math.Exp(sigma*f.rng.NormFloat64()))
	return delay, f.rng.Float64()
}

func boardSlug(path string) (string, bool) {
	rest, ok := strings.CutPrefix(path, "/v1/boards/")
	if !ok {
		return "", false
	}
	slug, tail, ok := strings.Cut(rest, "/")
	return slug, ok && tail == "jobs"
}

type cachedBoard struct {
	body []byte
	etag string
}

func (f *fakeGreenhouse) board(slug string) ([]byte, string) {
	if b, ok := f.boards.Load(slug); ok {
		if c, ok := b.(cachedBoard); ok {
			return c.body, c.etag
		}
	}
	type job struct {
		ID             int64  `json:"id"`
		Title          string `json:"title"`
		AbsoluteURL    string `json:"absolute_url"`
		Content        string `json:"content"`
		FirstPublished string `json:"first_published"`
		Location       struct {
			Name string `json:"name"`
		} `json:"location"`
	}
	jobs := make([]job, f.cfg.JobsPerBoard)
	for i := range jobs {
		title := benchTitles[(i+len(slug))%len(benchTitles)]
		jobs[i] = job{
			ID:             int64(i + 1),
			Title:          fmt.Sprintf("%s %d", title, i/len(benchTitles)+1),
			AbsoluteURL:    fmt.Sprintf("https://jobs.example/%s/%d", slug, i+1),
			Content:        html.EscapeString(fmt.Sprintf("<p>%s at %s. Build services in Go and Rust, work with Postgres, ship weekly. Salary £%d,000 per annum.</p>", title, slug, 40+i%60)),
			FirstPublished: time.Date(2026, 11, 1+i%28, 9, 0, 0, 0, time.UTC).Format(time.RFC3339),
		}
		jobs[i].Location.Name = benchCities[i%len(benchCities)]
	}
	body, _ := json.Marshal(map[string]any{"jobs": jobs})
	c := cachedBoard{body: body, etag: fmt.Sprintf(`"%s-v1"`, slug)}
	f.boards.Store(slug, c)
	return c.body, c.etag
}
