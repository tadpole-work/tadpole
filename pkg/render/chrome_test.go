package render

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

func TestDebuggerURL(t *testing.T) {
	var broken, reached atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached.Store(true)
		if r.URL.Path != "/json/version" || broken.Load() {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"Browser":"HeadlessChrome","webSocketDebuggerUrl":"ws://127.0.0.1:9222/devtools/browser/abc"}`))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	ctx := context.Background()
	got, err := Chrome{URL: "ws://" + u.Host, HTTP: srv.Client()}.debuggerURL(ctx)
	if err != nil || got != "ws://"+u.Host+"/devtools/browser/abc" {
		t.Fatalf("debuggerURL = %q, %v", got, err)
	}
	if got, err := (Chrome{URL: "ws://chrome:9222/devtools/browser/xyz"}).debuggerURL(ctx); err != nil || got != "ws://chrome:9222/devtools/browser/xyz" {
		t.Fatalf("a full debugger URL should pass through: %q, %v", got, err)
	}
	if _, err := (Chrome{URL: "ftp://chrome:9222"}).debuggerURL(ctx); err == nil {
		t.Error("ftp should be rejected")
	}
	broken.Store(true)
	if _, err := (Chrome{URL: srv.URL, HTTP: srv.Client()}).debuggerURL(ctx); err == nil {
		t.Error("a missing /json/version should fail")
	}
	if !reached.Load() {
		t.Error("no request reached the fake DevTools server")
	}
	if _, err := (Chrome{}).Render(ctx, "https://example.com"); !errors.Is(err, ErrNoChrome) {
		t.Errorf("unset URL: %v", err)
	}
}

func TestRenderWithChrome(t *testing.T) {
	addr := os.Getenv("TADPOLE_TEST_CHROME_URL")
	if addr == "" {
		t.Skip("set TADPOLE_TEST_CHROME_URL (for example ws://127.0.0.1:9222) to render with a real Chrome")
	}
	page := `data:text/html,<html><body><div id="jobs"></div><script>setTimeout(function(){document.getElementById("jobs").innerHTML='<a href="/jobs/1-graduate-analyst">Graduate Analyst</a>'},200)</script></body></html>`
	body, err := Chrome{URL: addr}.Render(context.Background(), page)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "Graduate Analyst") {
		t.Fatalf("script output missing from %s", body)
	}
}

func TestOnlyPublicHostsLoad(t *testing.T) {
	ctx := context.Background()
	p := &publicHosts{seen: map[string]bool{}}
	for raw, want := range map[string]bool{
		"https://93.184.215.14/jobs":         true,
		"http://127.0.0.1:8080/admin":        false,
		"http://10.0.0.5/":                   false,
		"http://169.254.169.254/latest/meta": false,
		"http://[::1]/":                      false,
		"http://[::ffff:192.168.1.1]/":       false,
		"file:///etc/passwd":                 false,
		"http://localhost/":                  false,
		"http://no-such-host.invalid/":       false,
	} {
		u, _ := url.Parse(raw)
		if got := p.allowed(ctx, u); got != want {
			t.Errorf("%s allowed = %v, want %v", raw, got, want)
		}
	}
}
