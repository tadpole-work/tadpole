package feed

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"tadpole.work/tadpole/pkg/store"
)

const (
	applyBatch    = 1000
	maxRecordSize = 32 << 20
)

var (
	ErrNoKey      = errors.New("no license key; buy one at tadpole.work and run tadpole sync --key <key>")
	errCursorGone = errors.New("cursor expired")
)

type RetryLater struct {
	After   time.Duration
	Message string
}

func (r *RetryLater) Error() string { return r.Message }

type Client struct {
	BaseURL   string
	Key       string
	MachineID string
	HTTP      *http.Client
}

type SyncResult struct {
	Upserted     int   `json:"upserted"`
	Closed       int   `json:"closed"`
	Cursor       int64 `json:"cursor"`
	FromSnapshot bool  `json:"fromSnapshot"`
}

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 10 * time.Minute}
}

func (c *Client) request(ctx context.Context, method, path string, body io.Reader, syncID string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.BaseURL, "/")+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Key)
	req.Header.Set("X-Tadpole-Machine", c.MachineID)
	req.Header.Set(SchemaHeader, SchemaVersion)
	if syncID != "" {
		req.Header.Set("X-Tadpole-Sync", syncID)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http().Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode == http.StatusOK {
		return res, nil
	}
	defer res.Body.Close()
	var e struct{ Error string }
	_ = json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&e)
	msg := e.Error
	if msg == "" {
		msg = res.Status
	}
	switch res.StatusCode {
	case http.StatusGone:
		return nil, errCursorGone
	case http.StatusTooManyRequests:
		seconds, _ := strconv.Atoi(res.Header.Get("Retry-After"))
		return nil, &RetryLater{After: time.Duration(seconds) * time.Second, Message: msg}
	}
	return nil, fmt.Errorf("feed: %s", msg)
}

func newSyncID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (c *Client) Sync(ctx context.Context, st *store.Store, progress func(string)) (SyncResult, error) {
	if c.Key == "" {
		return SyncResult{}, ErrNoKey
	}
	if progress == nil {
		progress = func(string) {}
	}
	syncID := newSyncID()
	var result SyncResult
	raw, err := st.Setting(ctx, store.FeedCursorSetting)
	if err != nil {
		return result, err
	}
	cursor, err := strconv.ParseInt(raw, 10, 64)
	if raw == "" || err != nil {
		if cursor, err = c.snapshot(ctx, st, syncID, &result, progress); err != nil {
			return result, err
		}
	}
	for {
		page, err := c.delta(ctx, st, cursor, syncID, &result)
		if errors.Is(err, errCursorGone) {
			progress("the local copy is too old for incremental sync; downloading a fresh snapshot")
			if cursor, err = c.snapshot(ctx, st, syncID, &result, progress); err != nil {
				return result, err
			}
			continue
		}
		if err != nil {
			return result, err
		}
		cursor = page.To
		result.Cursor = cursor
		if !page.More {
			return result, nil
		}
	}
}

func (c *Client) snapshot(ctx context.Context, st *store.Store, syncID string, result *SyncResult, progress func(string)) (int64, error) {
	res, err := c.request(ctx, http.MethodGet, "/v1/snapshot", nil, syncID)
	if err != nil {
		return 0, err
	}
	var link struct {
		URL string `json:"url"`
		To  int64  `json:"to"`
	}
	err = json.NewDecoder(res.Body).Decode(&link)
	res.Body.Close()
	if err != nil {
		return 0, err
	}
	if _, err := url.Parse(link.URL); err != nil {
		return 0, err
	}
	progress("downloading snapshot")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link.URL, nil)
	if err != nil {
		return 0, err
	}
	file, err := c.http().Do(req)
	if err != nil {
		return 0, err
	}
	defer file.Body.Close()
	if file.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("snapshot download answered %s", file.Status)
	}
	gz, err := gzip.NewReader(file.Body)
	if err != nil {
		return 0, err
	}
	header, records, err := readStream(gz)
	if err != nil {
		return 0, err
	}
	result.FromSnapshot = true
	var batch []store.FeedRecord
	flush := func(cursor int64) error {
		stats, err := st.ApplyFeed(ctx, batch, cursor)
		result.Upserted += stats.Upserted
		result.Closed += stats.Closed
		batch = batch[:0]
		return err
	}
	for rec, err := range records {
		if err != nil {
			return 0, err
		}
		batch = append(batch, rec)
		if len(batch) == applyBatch {
			if err := flush(0); err != nil {
				return 0, err
			}
			progress(fmt.Sprintf("applied %d jobs", result.Upserted))
		}
	}
	if err := flush(header.To); err != nil {
		return 0, err
	}
	return header.To, nil
}

func (c *Client) delta(ctx context.Context, st *store.Store, cursor int64, syncID string, result *SyncResult) (Header, error) {
	res, err := c.request(ctx, http.MethodGet, "/v1/feed?since="+strconv.FormatInt(cursor, 10), nil, syncID)
	if err != nil {
		return Header{}, err
	}
	defer res.Body.Close()
	header, records, err := readStream(res.Body)
	if err != nil {
		return Header{}, err
	}
	var page []store.FeedRecord
	for rec, err := range records {
		if err != nil {
			return Header{}, err
		}
		page = append(page, rec)
	}
	stats, err := st.ApplyFeed(ctx, page, header.To)
	result.Upserted += stats.Upserted
	result.Closed += stats.Closed
	return header, err
}

func readStream(r io.Reader) (Header, func(func(store.FeedRecord, error) bool), error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 1<<20), maxRecordSize)
	if !scanner.Scan() {
		if err := scanner.Err(); err != nil {
			return Header{}, nil, err
		}
		return Header{}, nil, errors.New("empty feed response")
	}
	var header Header
	if err := json.Unmarshal(scanner.Bytes(), &header); err != nil || header.V == 0 {
		return Header{}, nil, errors.New("the feed response has no header")
	}
	if header.V > Version {
		return Header{}, nil, fmt.Errorf("the feed needs a newer tadpole (format v%d); upgrade with go install", header.V)
	}
	return header, func(yield func(store.FeedRecord, error) bool) {
		for scanner.Scan() {
			var rec store.FeedRecord
			if err := json.Unmarshal(scanner.Bytes(), &rec); err != nil {
				yield(rec, err)
				return
			}
			if !yield(rec, nil) {
				return
			}
		}
		if err := scanner.Err(); err != nil {
			yield(store.FeedRecord{}, err)
		}
	}, nil
}

func (c *Client) Embed(ctx context.Context, text string) ([]byte, string, error) {
	if c.Key == "" {
		return nil, "", ErrNoKey
	}
	body, _ := json.Marshal(map[string]string{"text": text})
	res, err := c.request(ctx, http.MethodPost, "/v1/embed", bytes.NewReader(body), "")
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()
	var out EmbedResponse
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return nil, "", err
	}
	return out.Vector, out.Model, nil
}
