package feed

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
	"tadpole.work/tadpole/internal/embed"
	"tadpole.work/tadpole/internal/license"
	"tadpole.work/tadpole/internal/store"
)

const (
	Version          = 1
	maxPage          = 5000
	snapshotURLTTL   = 10 * time.Minute
	keepSnapshots    = 2
	embedPerMinute   = 60
	ChangelogKeep    = 30 * 24 * time.Hour
	MinClientVersion = "0.1.0"
)

var snapshotName = regexp.MustCompile(`^snapshot-\d+\.ndjson\.gz$`)

type Header struct {
	V         int    `json:"v"`
	Kind      string `json:"kind"`
	From      int64  `json:"from"`
	To        int64  `json:"to"`
	More      bool   `json:"more"`
	MinClient string `json:"minClient"`
}

type Server struct {
	Store       *store.Store
	Auth        *license.Authenticator
	Embedder    embed.Embedder
	SnapshotDir string
	Secret      string
	PublicURL   string
	Log         *slog.Logger

	mu       sync.Mutex
	limiters map[string]*rate.Limiter
}

func (s *Server) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/feed", s.feed)
	mux.HandleFunc("GET /v1/snapshot", s.snapshot)
	mux.HandleFunc("GET /v1/snapshots/{name}", s.snapshotFile)
	mux.HandleFunc("POST /v1/embed", s.embed)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func bearer(r *http.Request) string {
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return strings.TrimSpace(token)
}

func (s *Server) authFeed(w http.ResponseWriter, r *http.Request) bool {
	_, err := s.Auth.Feed(r.Context(), bearer(r), r.Header.Get("X-Tadpole-Machine"), r.Header.Get("X-Tadpole-Sync"))
	var limited *license.RateLimited
	switch {
	case err == nil:
		return true
	case errors.As(err, &limited):
		w.Header().Set("Retry-After", strconv.Itoa(int(limited.RetryAfter.Seconds())+1))
		writeError(w, http.StatusTooManyRequests, err.Error())
	case errors.Is(err, license.ErrUnauthorized):
		writeError(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, license.ErrRevoked), errors.Is(err, license.ErrTooManyMachines):
		writeError(w, http.StatusForbidden, err.Error())
	default:
		writeError(w, http.StatusBadRequest, err.Error())
	}
	return false
}

func (s *Server) feed(w http.ResponseWriter, r *http.Request) {
	if !s.authFeed(w, r) {
		return
	}
	since, err := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	if err != nil || since < 0 {
		writeError(w, http.StatusBadRequest, "since must be a cursor from a previous response or snapshot")
		return
	}
	limit := maxPage
	if n, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && n > 0 {
		limit = min(n, maxPage)
	}
	page, err := s.Store.Changes(r.Context(), since, limit)
	if errors.Is(err, store.ErrCursorExpired) {
		writeError(w, http.StatusGone, err.Error())
		return
	}
	if err != nil {
		s.Log.Error("feed changes", "err", err)
		writeError(w, http.StatusInternalServerError, "the feed is unavailable")
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("X-Tadpole-Min-Client", MinClientVersion)
	out, finish := compressed(w, r)
	defer finish()
	enc := json.NewEncoder(out)
	_ = enc.Encode(Header{V: Version, Kind: "delta", From: page.From, To: page.To, More: page.More, MinClient: MinClientVersion})
	for _, rec := range page.Records {
		if err := enc.Encode(rec); err != nil {
			return
		}
	}
}

func compressed(w http.ResponseWriter, r *http.Request) (io.Writer, func()) {
	if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		return w, func() {}
	}
	w.Header().Set("Content-Encoding", "gzip")
	gz := gzip.NewWriter(w)
	return gz, func() { _ = gz.Close() }
}

func (s *Server) sign(name string, expires int64) string {
	mac := hmac.New(sha256.New, []byte(s.Secret))
	fmt.Fprintf(mac, "%s|%d", name, expires)
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *Server) latestSnapshot() (string, error) {
	entries, err := os.ReadDir(s.SnapshotDir)
	if err != nil {
		return "", err
	}
	var names []string
	for _, e := range entries {
		if snapshotName.MatchString(e.Name()) {
			names = append(names, e.Name())
		}
	}
	if len(names) == 0 {
		return "", os.ErrNotExist
	}
	slices.SortFunc(names, func(a, b string) int { return snapshotSeq(a) - snapshotSeq(b) })
	return names[len(names)-1], nil
}

func snapshotSeq(name string) int {
	n, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(name, "snapshot-"), ".ndjson.gz"))
	return n
}

func (s *Server) snapshot(w http.ResponseWriter, r *http.Request) {
	if !s.authFeed(w, r) {
		return
	}
	name, err := s.latestSnapshot()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "no snapshot yet; try again in a few minutes")
		return
	}
	expires := time.Now().Add(snapshotURLTTL).Unix()
	u := fmt.Sprintf("%s/v1/snapshots/%s?exp=%d&sig=%s", strings.TrimRight(s.PublicURL, "/"), name, expires, s.sign(name, expires))
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"url": u, "to": snapshotSeq(name)})
}

func (s *Server) snapshotFile(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	expires, err := strconv.ParseInt(r.URL.Query().Get("exp"), 10, 64)
	if !snapshotName.MatchString(name) || err != nil || time.Now().Unix() > expires ||
		!hmac.Equal([]byte(r.URL.Query().Get("sig")), []byte(s.sign(name, expires))) {
		writeError(w, http.StatusForbidden, "this snapshot link has expired; request a new one")
		return
	}
	w.Header().Set("Content-Type", "application/gzip")
	http.ServeFile(w, r, filepath.Join(s.SnapshotDir, name))
}

func (s *Server) BuildSnapshot(ctx context.Context) (string, error) {
	if err := os.MkdirAll(s.SnapshotDir, 0o700); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(s.SnapshotDir, ".snapshot-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	buffered := bufio.NewWriterSize(tmp, 1<<20)
	gz := gzip.NewWriter(buffered)
	enc := json.NewEncoder(gz)
	var to int64
	err = s.Store.Snapshot(ctx, func(seq int64) error {
		to = seq
		return enc.Encode(Header{V: Version, Kind: "snapshot", To: seq, MinClient: MinClientVersion})
	}, func(j store.FeedJob) error {
		return enc.Encode(store.FeedRecord{Op: "upsert", JobID: j.ID, ObservedAt: j.ObservedAt, Job: &j})
	})
	if err == nil {
		err = gz.Close()
	}
	if err == nil {
		err = buffered.Flush()
	}
	if err == nil {
		err = tmp.Close()
	}
	if err != nil {
		tmp.Close()
		return "", err
	}
	name := fmt.Sprintf("snapshot-%d.ndjson.gz", to)
	if err := os.Rename(tmp.Name(), filepath.Join(s.SnapshotDir, name)); err != nil {
		return "", err
	}
	s.pruneSnapshots()
	return name, nil
}

func (s *Server) pruneSnapshots() {
	entries, err := os.ReadDir(s.SnapshotDir)
	if err != nil {
		return
	}
	var names []string
	for _, e := range entries {
		if snapshotName.MatchString(e.Name()) {
			names = append(names, e.Name())
		}
	}
	slices.SortFunc(names, func(a, b string) int { return snapshotSeq(a) - snapshotSeq(b) })
	for len(names) > keepSnapshots {
		_ = os.Remove(filepath.Join(s.SnapshotDir, names[0]))
		names = names[1:]
	}
}

func (s *Server) EmbedPending(ctx context.Context, batch int) (int, error) {
	if s.Embedder == nil {
		return 0, nil
	}
	pending, err := s.Store.JobsNeedingVectors(ctx, s.Embedder.Model(), batch)
	if err != nil || len(pending) == 0 {
		return 0, err
	}
	texts := make([]string, len(pending))
	for i, p := range pending {
		texts[i] = p.Text
	}
	vectors, err := s.Embedder.Embed(ctx, texts)
	if err != nil {
		return 0, err
	}
	items := make([]store.VectorItem, len(pending))
	for i, p := range pending {
		items[i] = store.VectorItem{JobID: p.ID, ContentHash: p.ContentHash, Vector: embed.Quantize(vectors[i])}
	}
	return len(items), s.Store.SaveVectors(ctx, s.Embedder.Model(), items)
}

func (s *Server) allowEmbed(licenseID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.limiters == nil {
		s.limiters = map[string]*rate.Limiter{}
	}
	l, ok := s.limiters[licenseID]
	if !ok {
		l = rate.NewLimiter(rate.Limit(float64(embedPerMinute)/60), embedPerMinute)
		s.limiters[licenseID] = l
	}
	return l.Allow()
}

type EmbedResponse struct {
	Model  string `json:"model"`
	Vector []byte `json:"vector"`
}

func (s *Server) embed(w http.ResponseWriter, r *http.Request) {
	l, err := s.Auth.License(r.Context(), bearer(r))
	if err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	if s.Embedder == nil {
		writeError(w, http.StatusServiceUnavailable, "semantic search is not available on this server")
		return
	}
	if !s.allowEmbed(l.ID) {
		w.Header().Set("Retry-After", "1")
		writeError(w, http.StatusTooManyRequests, "too many searches; slow down")
		return
	}
	var req struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&req); err != nil || strings.TrimSpace(req.Text) == "" {
		writeError(w, http.StatusBadRequest, "send {\"text\": \"a short search query\"}")
		return
	}
	if len([]rune(req.Text)) > embed.MaxQueryLength {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("queries are limited to %d characters; send a search query, not a CV", embed.MaxQueryLength))
		return
	}
	vectors, err := s.Embedder.Embed(r.Context(), []string{req.Text})
	if err != nil {
		writeError(w, http.StatusBadGateway, "the embedding service is unavailable")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(EmbedResponse{Model: s.Embedder.Model(), Vector: embed.Quantize(vectors[0])})
}
