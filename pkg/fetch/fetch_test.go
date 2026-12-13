package fetch

import (
	"net/http"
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
