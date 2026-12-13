package ratelimit

import (
	"context"
	"testing"
	"time"
)

func TestPerHostIsolation(t *testing.T) {
	const oneRequestPerSecond, burstOfOne = 1, 1
	h := New(oneRequestPerSecond, burstOfOne)
	ctx := context.Background()
	if err := h.Wait(ctx, "a.example"); err != nil {
		t.Fatal(err)
	}
	t.Run("another host has its own bucket", func(t *testing.T) {
		start := time.Now()
		if err := h.Wait(ctx, "b.example"); err != nil {
			t.Fatal(err)
		}
		if d := time.Since(start); d > 50*time.Millisecond {
			t.Fatalf("second host waited %v", d)
		}
	})
	t.Run("an empty bucket outlasts a short deadline", func(t *testing.T) {
		short, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
		defer cancel()
		if err := h.Wait(short, "a.example"); err == nil {
			t.Fatal("expected a.example to be rate limited")
		}
	})
}

func TestClusterGroupsWorkdayTenantsByDataCentre(t *testing.T) {
	for host, want := range map[string]string{
		"blackrock.wd1.myworkdayjobs.com": "wd1.myworkdayjobs.com",
		"citi.wd5.myworkdayjobs.com":      "wd5.myworkdayjobs.com",
		"boards-api.greenhouse.io":        "boards-api.greenhouse.io",
	} {
		if got := Cluster(host); got != want {
			t.Errorf("Cluster(%q) = %q, want %q", host, got, want)
		}
	}
}
