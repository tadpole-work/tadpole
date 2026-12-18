package discover

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"tadpole.work/tadpole/pkg/fetch"
	"tadpole.work/tadpole/pkg/source"
)

const (
	commonCrawlData = "https://data.commoncrawl.org"
	clusterProbe    = 64 << 10
	clusterChunk    = 1 << 20
	clusterMaxSize  = 1 << 36
)

var crawlID = regexp.MustCompile(`CC-MAIN-\d{4}-\d{2}\b`)

var HarvestPatterns = map[string][]string{
	"greenhouse":      {"boards.greenhouse.io/*", "job-boards.greenhouse.io/*", "job-boards.eu.greenhouse.io/*"},
	"lever":           {"jobs.lever.co/*", "jobs.eu.lever.co/*"},
	"ashby":           {"jobs.ashbyhq.com/*"},
	"workable":        {"apply.workable.com/*"},
	"smartrecruiters": {"jobs.smartrecruiters.com/*", "careers.smartrecruiters.com/*"},
	"workday":         {"*.myworkdayjobs.com"},
	"recruitee":       {"*.recruitee.com"},
	"teamtailor":      {"*.teamtailor.com"},
	"personio":        {"*.jobs.personio.de", "*.jobs.personio.com"},
	"icims":           {"*.icims.com"},
}

func HarvestPlatforms() []string {
	out := make([]string, 0, len(HarvestPatterns))
	for p := range HarvestPatterns {
		out = append(out, p)
	}
	slices.Sort(out)
	return out
}

type Harvester struct {
	Client *fetch.Client
	Crawl  string
	Crawls int
	Base   string
}

type cdxBlock struct {
	file           string
	offset, length int64
}

func (h Harvester) Boards(ctx context.Context, platform string) (boards []Board, skipped []error, err error) {
	patterns := HarvestPatterns[platform]
	if patterns == nil {
		return nil, nil, fmt.Errorf("no harvest patterns for %q; choose from %s", platform, strings.Join(HarvestPlatforms(), ", "))
	}
	if h.Base == "" {
		h.Base = commonCrawlData
	}
	crawls := []string{h.Crawl}
	if h.Crawl == "" {
		if crawls, err = h.latestCrawls(ctx); err != nil {
			return nil, nil, err
		}
	}
	seen := map[string]bool{}
	for _, crawl := range crawls {
		for _, pattern := range patterns {
			found, err := h.pattern(ctx, crawl, surtPrefix(pattern), platform, seen)
			boards = append(boards, found...)
			if ctx.Err() != nil {
				return nil, nil, ctx.Err()
			}
			if err != nil {
				skipped = append(skipped, fmt.Errorf("%s in %s: %w", pattern, crawl, err))
			}
		}
	}
	if len(boards) == 0 && len(skipped) > 0 {
		return nil, nil, errors.Join(skipped...)
	}
	return boards, skipped, nil
}

func surtPrefix(pattern string) string {
	host, end := strings.TrimSuffix(pattern, "/*"), ")/"
	if sub, ok := strings.CutPrefix(pattern, "*."); ok {
		host, end = sub, ","
	}
	labels := strings.Split(host, ".")
	slices.Reverse(labels)
	return strings.Join(labels, ",") + end
}

func (h Harvester) latestCrawls(ctx context.Context) ([]string, error) {
	list := h.Base + "/cc-index/collections/index.html"
	res, err := h.Client.Get(ctx, list, "")
	if err == nil && res.Status != http.StatusOK {
		err = fmt.Errorf("HTTP %d", res.Status)
	}
	if err != nil {
		return nil, fmt.Errorf("list Common Crawl snapshots: %w", err)
	}
	ids := crawlID.FindAllString(string(res.Body), -1)
	slices.Sort(ids)
	ids = slices.Compact(ids)
	slices.Reverse(ids)
	if len(ids) == 0 {
		return nil, fmt.Errorf("no Common Crawl snapshots listed at %s", list)
	}
	return ids[:min(len(ids), max(h.Crawls, 1))], nil
}

func (h Harvester) pattern(ctx context.Context, crawl, prefix, platform string, seen map[string]bool) ([]Board, error) {
	dir := h.Base + "/cc-index/collections/" + crawl + "/indexes/"
	blocks, err := h.blocks(ctx, dir+"cluster.idx", prefix)
	if err != nil {
		return nil, fmt.Errorf("cluster.idx: %w", err)
	}
	var out []Board
	for _, b := range blocks {
		res, err := h.Client.GetRange(ctx, dir+b.file, b.offset, b.length)
		if err == nil && res.Status != http.StatusPartialContent {
			err = fmt.Errorf("HTTP %d", res.Status)
		}
		if err != nil {
			return out, fmt.Errorf("%s at %d: %w", b.file, b.offset, err)
		}
		zr, err := gzip.NewReader(bytes.NewReader(res.Body))
		if err != nil {
			return out, fmt.Errorf("%s at %d: %w", b.file, b.offset, err)
		}
		lines := bufio.NewScanner(zr)
		lines.Buffer(nil, 4<<20)
		for lines.Scan() {
			surt, rest, _ := strings.Cut(lines.Text(), " ")
			if !strings.HasPrefix(surt, prefix) {
				continue
			}
			_, record, _ := strings.Cut(rest, " ")
			var capture struct {
				URL string `json:"url"`
			}
			if json.Unmarshal([]byte(record), &capture) != nil {
				continue
			}
			found, ok := FromURL(capture.URL)
			key := strings.ToLower(found.BoardSlug)
			if !ok || found.ATS != platform || seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, found)
		}
		if err := lines.Err(); err != nil {
			return out, fmt.Errorf("%s at %d: %w", b.file, b.offset, err)
		}
	}
	return out, nil
}

func (h Harvester) blocks(ctx context.Context, cluster, prefix string) ([]cdxBlock, error) {
	lo, hi := int64(0), int64(clusterMaxSize)
	for hi-lo > clusterChunk {
		mid := lo + (hi-lo)/2
		body, err := h.clusterRange(ctx, cluster, mid, clusterProbe)
		if err != nil {
			return nil, err
		}
		_, after, _ := bytes.Cut(body, []byte("\n"))
		line, _, whole := bytes.Cut(after, []byte("\n"))
		if whole && string(line) < prefix {
			lo = mid
		} else {
			hi = mid
		}
	}
	var out []cdxBlock
	var previous, carry []byte
	for offset, partial := lo, lo > 0; ; offset += clusterChunk {
		body, err := h.clusterRange(ctx, cluster, offset, clusterChunk)
		if err != nil {
			return nil, err
		}
		data := slices.Concat(carry, body)
		if partial {
			_, data, _ = bytes.Cut(data, []byte("\n"))
			partial = false
		}
		for {
			line, rest, whole := bytes.Cut(data, []byte("\n"))
			if !whole && len(body) == clusterChunk {
				carry = bytes.Clone(data)
				break
			}
			data = rest
			if len(line) == 0 && !whole {
				if b, ok := parseCluster(previous); ok {
					out = append(out, b)
				}
				return out, nil
			}
			matches := bytes.HasPrefix(line, []byte(prefix))
			if !matches && string(line) < prefix {
				previous = bytes.Clone(line)
				continue
			}
			if previous != nil {
				if b, ok := parseCluster(previous); ok {
					out = append(out, b)
				}
				previous = nil
			}
			if !matches {
				return out, nil
			}
			if b, ok := parseCluster(line); ok {
				out = append(out, b)
			}
		}
	}
}

func (h Harvester) clusterRange(ctx context.Context, cluster string, offset, length int64) ([]byte, error) {
	res, err := h.Client.GetRange(ctx, cluster, offset, length)
	switch {
	case err != nil:
		return nil, err
	case res.Status == http.StatusRequestedRangeNotSatisfiable:
		return nil, nil
	case res.Status != http.StatusPartialContent:
		return nil, fmt.Errorf("HTTP %d", res.Status)
	}
	return res.Body, nil
}

func parseCluster(line []byte) (cdxBlock, bool) {
	f := strings.Split(string(line), "\t")
	if len(f) < 4 {
		return cdxBlock{}, false
	}
	offset, err1 := strconv.ParseInt(f[2], 10, 64)
	length, err2 := strconv.ParseInt(f[3], 10, 64)
	return cdxBlock{file: f[1], offset: offset, length: length}, err1 == nil && err2 == nil && length > 0
}

func Verify(ctx context.Context, sources source.Registry, b Board) (Found, error) {
	return verify(ctx, sources, b, true)
}
