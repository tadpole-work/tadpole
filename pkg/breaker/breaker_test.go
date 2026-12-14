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

func TestBlockReportsOnlyTheFirstBlock(t *testing.T) {
	b := New(3, time.Minute)
	now := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	b.now = func() time.Time { return now }
	if !b.Block("wd3.myworkdayjobs.com", 12*time.Hour) {
		t.Fatal("the first block should report a new block")
	}
	if b.Block("wd3.myworkdayjobs.com", 12*time.Hour) {
		t.Fatal("blocking an open host again should not report a new block")
	}
	if until, open := b.OpenUntil("wd3.myworkdayjobs.com"); !open || !until.Equal(now.Add(12*time.Hour)) {
		t.Fatalf("open %v until %v", open, until)
	}
}
