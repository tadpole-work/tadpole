package breaker

import (
	"sync"
	"time"
)

const maxServerRequestedPause = time.Hour

type Breaker struct {
	mu        sync.Mutex
	threshold int
	cooldown  time.Duration
	now       func() time.Time
	hosts     map[string]*hostState
}

type hostState struct {
	consecutiveFailures int
	openUntil           time.Time
}

func New(threshold int, cooldown time.Duration) *Breaker {
	return &Breaker{threshold: threshold, cooldown: cooldown, now: time.Now, hosts: map[string]*hostState{}}
}

func (b *Breaker) OpenUntil(host string) (time.Time, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.hosts[host]
	if s == nil || !b.now().Before(s.openUntil) {
		return time.Time{}, false
	}
	return s.openUntil, true
}

func (b *Breaker) Succeeded(host string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.hosts, host)
}

func (b *Breaker) Failed(host string, retryAfter time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.hosts[host]
	if s == nil {
		s = &hostState{}
		b.hosts[host] = s
	}
	s.consecutiveFailures++
	now := b.now()
	if retryAfter > 0 {
		s.openUntil = later(s.openUntil, now.Add(min(retryAfter, maxServerRequestedPause)))
	}
	if s.consecutiveFailures >= b.threshold {
		s.openUntil = later(s.openUntil, now.Add(b.cooldown))
		s.consecutiveFailures = b.threshold - 1
	}
}

func (b *Breaker) Block(host string, d time.Duration) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.hosts[host]
	if s == nil {
		s = &hostState{}
		b.hosts[host] = s
	}
	now := b.now()
	wasOpen := now.Before(s.openUntil)
	s.openUntil = later(s.openUntil, now.Add(d))
	return !wasOpen
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
