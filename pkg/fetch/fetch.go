package fetch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

const (
	UserAgent      = "tadpole-bot/0.1 (+https://tadpole.work/bot)"
	maxBodyBytes   = 64 << 20
	maxAttempts    = 4
	defaultBackoff = 2 * time.Second
	maxRetryWait   = 30 * time.Second
)

var (
	ErrChallenged = errors.New("blocked by the site's bot protection")
	ErrTooLarge   = errors.New("response too large")
)

type Response struct {
	Status     int
	ETag       string
	RetryAfter time.Duration
	Body       []byte
}

type Client struct {
	HTTP      *http.Client
	Backoff   time.Duration
	UserAgent string
	MaxBody   int64
}

func New() *Client {
	return &Client{HTTP: &http.Client{Timeout: 60 * time.Second}}
}

func (c *Client) Get(ctx context.Context, url, etag string) (Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Response{}, err
	}
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	return c.do(req)
}

func (c *Client) GetPage(ctx context.Context, url string) (Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Response{}, err
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	return c.do(req)
}

func (c *Client) GetText(ctx context.Context, url string) (Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Response{}, err
	}
	req.Header.Set("Accept", "text/plain,*/*;q=0.8")
	return c.do(req)
}

func (c *Client) GetRange(ctx context.Context, url string, offset, length int64) (Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Response{}, err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", offset, offset+length-1))
	return c.do(req)
}

func (c *Client) PostJSON(ctx context.Context, url string, body []byte) (Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return Response{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	return c.do(req)
}

func (c *Client) do(req *http.Request) (Response, error) {
	ua := c.UserAgent
	if ua == "" {
		ua = UserAgent
	}
	req.Header.Set("User-Agent", ua)
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", "application/json")
	}
	for attempt := 1; ; attempt++ {
		out, err := c.once(req)
		if err != nil || !retryable(out.Status) || attempt == maxAttempts {
			return out, err
		}
		wait := out.RetryAfter
		if wait == 0 {
			wait = c.backoff() << (attempt - 1)
		}
		if wait > maxRetryWait {
			return out, nil
		}
		select {
		case <-req.Context().Done():
			return out, req.Context().Err()
		case <-time.After(wait):
		}
		if req.GetBody != nil {
			if req.Body, err = req.GetBody(); err != nil {
				return out, err
			}
		}
	}
}

func retryable(status int) bool {
	return status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable
}

func (c *Client) backoff() time.Duration {
	if c.Backoff > 0 {
		return c.Backoff
	}
	return defaultBackoff
}

func (c *Client) once(req *http.Request) (Response, error) {
	res, err := c.HTTP.Do(req)
	if err != nil {
		return Response{}, err
	}
	defer res.Body.Close()

	out := Response{Status: res.StatusCode, ETag: res.Header.Get("ETag"), RetryAfter: RetryAfter(res.Header.Get("Retry-After"), time.Now())}
	if res.Header.Get("Cf-Mitigated") == "challenge" {
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
		return out, fmt.Errorf("%w (%s)", ErrChallenged, req.URL.Host)
	}
	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusPartialContent {
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
		return out, nil
	}
	limit := int64(maxBodyBytes)
	if c.MaxBody > 0 {
		limit = c.MaxBody
	}
	out.Body, err = io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return out, err
	}
	if int64(len(out.Body)) > limit {
		return out, fmt.Errorf("%w: response from %s exceeds %d bytes", ErrTooLarge, req.URL.Host, limit)
	}
	return out, nil
}

func RetryAfter(header string, now time.Time) time.Duration {
	if header == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(header); err == nil && seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	if at, err := http.ParseTime(header); err == nil && at.After(now) {
		return at.Sub(now)
	}
	return 0
}
