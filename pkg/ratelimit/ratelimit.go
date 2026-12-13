package ratelimit

import (
	"context"
	"regexp"
	"strings"
	"sync"

	"golang.org/x/time/rate"
)

type HostLimiter struct {
	mu    sync.Mutex
	rps   rate.Limit
	burst int
	hosts map[string]*rate.Limiter
}

func New(rps float64, burst int) *HostLimiter {
	return &HostLimiter{rps: rate.Limit(rps), burst: burst, hosts: map[string]*rate.Limiter{}}
}

func (h *HostLimiter) Wait(ctx context.Context, host string) error {
	return h.limiter(host).Wait(ctx)
}

func (h *HostLimiter) limiter(host string) *rate.Limiter {
	h.mu.Lock()
	defer h.mu.Unlock()
	l, ok := h.hosts[host]
	if !ok {
		l = rate.NewLimiter(h.rps, h.burst)
		h.hosts[host] = l
	}
	return l
}

var workdayTenantHost = regexp.MustCompile(`^[a-z0-9-]+\.(wd\d+\.myworkdayjobs\.com)$`)

func Cluster(host string) string {
	if m := workdayTenantHost.FindStringSubmatch(strings.ToLower(host)); m != nil {
		return m[1]
	}
	return host
}
