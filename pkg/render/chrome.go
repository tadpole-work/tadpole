package render

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/cdp"
	"github.com/go-rod/rod/lib/proto"

	"tadpole.work/tadpole/pkg/fetch"
)

const (
	defaultTimeout     = 25 * time.Second
	defaultIdle        = time.Second
	defaultMaxRequests = 150
	defaultMaxBytes    = 8 << 20
	versionBodyLimit   = 64 << 10
	readGrace          = 5 * time.Second
)

var (
	ErrNoChrome  = errors.New("no Chrome DevTools endpoint configured")
	ErrTooLarge  = errors.New("rendered page is too large")
	blockedTypes = map[proto.NetworkResourceType]bool{
		proto.NetworkResourceTypeImage: true, proto.NetworkResourceTypeMedia: true, proto.NetworkResourceTypeFont: true,
		proto.NetworkResourceTypeStylesheet: true, proto.NetworkResourceTypeWebSocket: true, proto.NetworkResourceTypeEventSource: true,
		proto.NetworkResourceTypeManifest: true, proto.NetworkResourceTypePing: true, proto.NetworkResourceTypeCSPViolationReport: true,
	}
)

type Chrome struct {
	URL         string
	UserAgent   string
	Timeout     time.Duration
	Idle        time.Duration
	MaxRequests int
	MaxBytes    int
	HTTP        *http.Client
	Resolver    *net.Resolver
}

func (c Chrome) Render(ctx context.Context, pageURL string) ([]byte, error) {
	if strings.TrimSpace(c.URL) == "" {
		return nil, ErrNoChrome
	}
	budget := or(c.Timeout, defaultTimeout)
	ctx, cancel := context.WithTimeout(ctx, budget+readGrace)
	defer cancel()
	settle, cancelSettle := context.WithTimeout(ctx, budget)
	defer cancelSettle()
	ws, err := c.debuggerURL(ctx)
	if err != nil {
		return nil, fmt.Errorf("chrome at %s: %w", c.URL, err)
	}
	conn := &cdp.WebSocket{}
	if err := conn.Connect(ctx, ws, nil); err != nil {
		return nil, fmt.Errorf("chrome at %s: %w", c.URL, err)
	}
	defer func() { _ = conn.Close() }()
	browser := rod.New().Context(ctx).Client(cdp.New().Start(conn))
	if err := browser.Connect(); err != nil {
		return nil, fmt.Errorf("chrome at %s: %w", c.URL, err)
	}
	private, err := browser.Incognito()
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = proto.TargetDisposeBrowserContext{BrowserContextID: private.BrowserContextID}.Call(browser.Context(context.Background()))
	}()
	page, err := private.Page(proto.TargetCreateTarget{})
	if err != nil {
		return nil, err
	}
	if c.UserAgent != "" {
		if err := (proto.NetworkSetUserAgentOverride{UserAgent: c.UserAgent}).Call(page); err != nil {
			return nil, err
		}
	}
	router := page.HijackRequests()
	var requests atomic.Int64
	limit := int64(or(c.MaxRequests, defaultMaxRequests))
	hosts := publicHosts{resolver: c.Resolver, seen: map[string]bool{}}
	if err := router.Add("*", "", func(h *rod.Hijack) {
		if blockedTypes[h.Request.Type()] || requests.Add(1) > limit {
			h.Response.Fail(proto.NetworkErrorReasonBlockedByClient)
			return
		}
		if !hosts.allowed(ctx, h.Request.URL()) {
			h.Response.Fail(proto.NetworkErrorReasonAddressUnreachable)
			return
		}
		h.ContinueRequest(&proto.FetchContinueRequest{})
	}); err != nil {
		return nil, err
	}
	go router.Run()
	defer func() { _ = router.Stop() }()
	waiting := page.Context(settle)
	idle := waiting.WaitRequestIdle(or(c.Idle, defaultIdle), nil, nil, nil)
	if err := waiting.Navigate(pageURL); err != nil {
		return nil, fmt.Errorf("load %s: %w", pageURL, err)
	}
	idle()
	html, err := page.HTML()
	if err != nil {
		return nil, err
	}
	if len(html) > or(c.MaxBytes, defaultMaxBytes) {
		return nil, fmt.Errorf("%w: %s is %d bytes", ErrTooLarge, pageURL, len(html))
	}
	return []byte(html), nil
}

func (c Chrome) debuggerURL(ctx context.Context) (string, error) {
	u, err := url.Parse(strings.TrimSpace(c.URL))
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("%q is not a ws:// or http:// DevTools address", c.URL)
	}
	if strings.HasPrefix(u.Path, "/devtools/") {
		return u.String(), nil
	}
	scheme := map[string]string{"ws": "http", "wss": "https", "http": "http", "https": "https"}[u.Scheme]
	if scheme == "" {
		return "", fmt.Errorf("%q is not a ws:// or http:// DevTools address", c.URL)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, scheme+"://"+u.Host+"/json/version", nil)
	if err != nil {
		return "", err
	}
	if net.ParseIP(u.Hostname()) == nil && u.Hostname() != "localhost" {
		req.Host = "localhost"
	}
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("/json/version answered HTTP %d", res.StatusCode)
	}
	var v struct {
		WebSocket string `json:"webSocketDebuggerUrl"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, versionBodyLimit)).Decode(&v); err != nil {
		return "", fmt.Errorf("/json/version: %w", err)
	}
	ws, err := url.Parse(v.WebSocket)
	if err != nil || ws.Path == "" {
		return "", fmt.Errorf("/json/version gave no debugger URL")
	}
	ws.Host = u.Host
	if u.Scheme == "https" || u.Scheme == "wss" {
		ws.Scheme = "wss"
	}
	return ws.String(), nil
}

func or[T comparable](v, def T) T {
	var zero T
	if v == zero {
		return def
	}
	return v
}

type publicHosts struct {
	resolver *net.Resolver
	mu       sync.Mutex
	seen     map[string]bool
}

func (p *publicHosts) allowed(ctx context.Context, u *url.URL) bool {
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	p.mu.Lock()
	ok, known := p.seen[host]
	p.mu.Unlock()
	if known {
		return ok
	}
	ok = p.resolve(ctx, host)
	p.mu.Lock()
	p.seen[host] = ok
	p.mu.Unlock()
	return ok
}

func (p *publicHosts) resolve(ctx context.Context, host string) bool {
	if ip, err := netip.ParseAddr(host); err == nil {
		return fetch.Public(ip.Unmap())
	}
	resolver := p.resolver
	if resolver == nil {
		resolver = net.DefaultResolver
	}
	ips, err := resolver.LookupNetIP(ctx, "ip", host)
	if err != nil || len(ips) == 0 {
		return false
	}
	for _, ip := range ips {
		if !fetch.Public(ip.Unmap()) {
			return false
		}
	}
	return true
}
