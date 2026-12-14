package fetch

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"
)

func TestRetryAfter(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	for header, want := range map[string]time.Duration{
		"":    0,
		"120": 2 * time.Minute,
		"-5":  0,
		now.Add(90 * time.Second).Format(http.TimeFormat): 90 * time.Second,
		"Sun, 01 Jan 2006 00:00:00 GMT":                   0,
		"soon":                                            0,
	} {
		if got := RetryAfter(header, now); got != want {
			t.Errorf("RetryAfter(%q) = %v, want %v", header, got, want)
		}
	}
}

func TestRetriesRateLimitsAndResendsTheBody(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if string(body) != `{"q":1}` {
			t.Errorf("attempt %d sent body %q", calls.Load()+1, body)
		}
		if calls.Add(1) < 3 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), Backoff: time.Millisecond}
	res, err := c.PostJSON(context.Background(), srv.URL, []byte(`{"q":1}`))
	if err != nil || res.Status != http.StatusOK || calls.Load() != 3 {
		t.Fatalf("status %d after %d calls: %v", res.Status, calls.Load(), err)
	}
}

func TestBotChallengeIsNotRetried(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.Header().Set("Cf-Mitigated", "challenge")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), Backoff: time.Millisecond}
	if _, err := c.Get(context.Background(), srv.URL, ""); !errors.Is(err, ErrChallenged) || calls.Load() != 1 {
		t.Fatalf("err %v after %d calls, want ErrChallenged after 1", err, calls.Load())
	}
}

func TestGivesUpWhenTheServerAsksForALongWait(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "3600")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	res, err := (&Client{HTTP: srv.Client()}).Get(context.Background(), srv.URL, "")
	if err != nil || res.Status != http.StatusTooManyRequests || res.RetryAfter != time.Hour || calls.Load() != 1 {
		t.Fatalf("status %d retryAfter %v after %d calls: %v", res.Status, res.RetryAfter, calls.Load(), err)
	}
}

func TestNewPublicRefusesLocalAddresses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("{}")) }))
	defer srv.Close()
	if _, err := NewPublic().Get(context.Background(), srv.URL, ""); !errors.Is(err, ErrNotPublic) {
		t.Fatalf("loopback: want ErrNotPublic, got %v", err)
	}
	for addr, want := range map[string]bool{
		"8.8.8.8": true, "2606:4700::1111": true, "127.0.0.1": false, "10.1.2.3": false, "192.168.0.1": false,
		"169.254.169.254": false, "100.64.0.1": false, "::1": false, "fd00::1": false, "::ffff:127.0.0.1": false, "0.0.0.0": false,
	} {
		if got := Public(netip.MustParseAddr(addr)); got != want {
			t.Errorf("Public(%s) = %v, want %v", addr, got, want)
		}
	}
}
