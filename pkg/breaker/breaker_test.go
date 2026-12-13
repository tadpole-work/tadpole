package breaker

import (
	"testing"
	"time"
)

func TestOpensAfterThresholdAndHalfOpensAfterCooldown(t *testing.T) {
	start := time.Now()
	b := New(3, 5*time.Minute)
	b.now = func() time.Time { return start }
	b.Failed("h", 0)
	b.Failed("h", 0)
	if _, open := b.OpenUntil("h"); open {
		t.Fatal("open before reaching the threshold")
	}
	b.Failed("h", 0)
	if _, open := b.OpenUntil("h"); !open {
		t.Fatal("not open after three failures")
	}
	if _, open := b.OpenUntil("other"); open {
		t.Fatal("another host was affected")
	}

	b.now = func() time.Time { return start.Add(6 * time.Minute) }
	if _, open := b.OpenUntil("h"); open {
		t.Fatal("still open after the cooldown")
	}
	t.Run("one failure while half-open reopens", func(t *testing.T) {
		b.Failed("h", 0)
		if _, open := b.OpenUntil("h"); !open {
			t.Fatal("did not reopen")
		}
	})
	t.Run("a success closes it", func(t *testing.T) {
		b.Succeeded("h")
		if _, open := b.OpenUntil("h"); open {
			t.Fatal("still open after a success")
		}
	})
}

func TestRetryAfterPausesImmediatelyButIsCapped(t *testing.T) {
	start := time.Now()
	b := New(3, 5*time.Minute)
	b.now = func() time.Time { return start }
	b.Failed("h", 30*time.Second)
	until, open := b.OpenUntil("h")
	if !open || !until.Equal(start.Add(30*time.Second)) {
		t.Fatalf("until=%v open=%v", until, open)
	}
	b.Failed("slow", 48*time.Hour)
	if until, _ := b.OpenUntil("slow"); until.After(start.Add(maxServerRequestedPause)) {
		t.Fatalf("Retry-After was not capped: %v", until)
	}
}
