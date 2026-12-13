package server

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"tadpole.work/tadpole/internal/crawl"
)

type Pinger interface {
	Ping(ctx context.Context) error
}

type Runner interface {
	Run(ctx context.Context, trigger string, onlyIDs []string) (crawl.Summary, error)
}

type Server struct {
	DB         Pinger
	Crawler    Runner
	AdminToken string
	Version    string
	Log        *slog.Logger
	BaseCtx    context.Context
	Metrics    *prometheus.Registry
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.healthz)
	if s.Metrics != nil {
		mux.Handle("GET /metrics", promhttp.HandlerFor(s.Metrics, promhttp.HandlerOpts{}))
	}
	mux.Handle("POST /admin/crawl", s.requireToken(http.HandlerFunc(s.adminCrawl)))
	return mux
}

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	err := s.DB.Ping(ctx)
	code := http.StatusOK
	if err != nil {
		code = http.StatusServiceUnavailable
	}
	writeJSON(w, code, map[string]any{"ok": err == nil, "db": err == nil, "version": s.Version})
}

type crawlRequest struct {
	CompanyIDs []string `json:"companyIds"`
	Wait       bool     `json:"wait"`
}

func (s *Server) adminCrawl(w http.ResponseWriter, r *http.Request) {
	var req crawlRequest
	if r.ContentLength != 0 {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
			return
		}
	}
	if len(req.CompanyIDs) > 1000 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "at most 1000 companyIds"})
		return
	}
	if req.Wait {
		sum, err := s.Crawler.Run(r.Context(), "admin", req.CompanyIDs)
		if err != nil {
			s.Log.Error("admin crawl", "err", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "crawl failed"})
			return
		}
		writeJSON(w, http.StatusOK, sum)
		return
	}
	go func() {
		if _, err := s.Crawler.Run(s.BaseCtx, "admin", req.CompanyIDs); err != nil {
			s.Log.Error("admin crawl", "err", err)
		}
	}()
	writeJSON(w, http.StatusAccepted, map[string]bool{"started": true})
}

func (s *Server) requireToken(next http.Handler) http.Handler {
	want := []byte("Bearer " + s.AdminToken)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := []byte(strings.TrimSpace(r.Header.Get("Authorization")))
		if subtle.ConstantTimeCompare(got, want) != 1 {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
