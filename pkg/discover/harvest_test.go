package discover

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"tadpole.work/tadpole/pkg/fetch"
)

type fakeCrawl struct {
	cluster, cdx bytes.Buffer
	zw           *gzip.Writer
}

func (c *fakeCrawl) block(urls ...string) {
	offset := c.cdx.Len()
	if c.zw == nil {
		c.zw = gzip.NewWriter(&c.cdx)
	}
	zw := c.zw
	zw.Reset(&c.cdx)
	for _, u := range urls {
		fmt.Fprintf(zw, "%s 20261108173339 {\"url\": \"https://%s\", \"status\": \"200\"}\n", testSURT(u), u)
	}
	zw.Close()
	fmt.Fprintf(&c.cluster, "%s 20261108173339\tcdx-00000.gz\t%d\t%d\t1\n", testSURT(urls[0]), offset, c.cdx.Len()-offset)
}

func (c *fakeCrawl) filler(format string, n int) {
	for i := range n {
		c.block(fmt.Sprintf(format, i))
	}
}

func testSURT(u string) string {
	host, path, _ := strings.Cut(u, "/")
	return strings.TrimSuffix(surtPrefix(host+"/*"), "/") + "/" + strings.ToLower(path)
}

func TestSURTPrefix(t *testing.T) {
	for pattern, want := range map[string]string{
		"jobs.lever.co/*":     "co,lever,jobs)/",
		"*.myworkdayjobs.com": "com,myworkdayjobs,",
	} {
		if got := surtPrefix(pattern); got != want {
			t.Errorf("surtPrefix(%q) = %q, want %q", pattern, got, want)
		}
	}
}

func TestHarvesterBoards(t *testing.T) {
	var newest, older fakeCrawl
	newest.filler("pad%06d.aaa.co/", 55000)
	newest.block("jobs.eu.lever.co/umbrella")
	newest.block("help.lever.co/docs", "jobs.lever.co/acme", "jobs.lever.co/acme/1f0c-22?utm_source=x")
	newest.block("jobs.lever.co/Acme/apply", "jobs.lever.co/globex/9a")
	newest.block("jobs.lever.co/zeta", "www.lever.co/pricing")
	newest.filler("pad%06d.zzz.co/", 2000)
	if newest.cluster.Len() < 3*clusterChunk {
		t.Fatalf("cluster.idx is %d bytes: too small to need a search", newest.cluster.Len())
	}
	older.block("jobs.lever.co/acme", "jobs.lever.co/hooli")

	files := map[string]*bytes.Buffer{
		"/cc-index/collections/CC-MAIN-2026-47/indexes/cluster.idx":  &newest.cluster,
		"/cc-index/collections/CC-MAIN-2026-47/indexes/cdx-00000.gz": &newest.cdx,
		"/cc-index/collections/CC-MAIN-2026-43/indexes/cluster.idx":  &older.cluster,
		"/cc-index/collections/CC-MAIN-2026-43/indexes/cdx-00000.gz": &older.cdx,
	}
	var requests, bytesServed int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		switch file := files[r.URL.Path]; {
		case r.URL.Path == "/cc-index/collections/index.html":
			fmt.Fprint(w, `<a href="CC-MAIN-2026-34/">CC-MAIN-2026-34</a> <a>CC-MAIN-2026-47</a> <a>CC-MAIN-2026-39</a> <a>CC-MAIN-2026-43</a>`)
		case strings.Contains(r.URL.Path, "CC-MAIN-2026-39"):
			http.Error(w, "broken", http.StatusForbidden)
		case file == nil || r.Header.Get("Range") == "":
			t.Errorf("unexpected request %s (Range %q)", r.URL, r.Header.Get("Range"))
			http.NotFound(w, r)
		default:
			counted := &countingWriter{ResponseWriter: w}
			http.ServeContent(counted, r, "", time.Time{}, bytes.NewReader(file.Bytes()))
			bytesServed += counted.n
		}
	}))
	defer srv.Close()

	h := Harvester{Client: fetch.New(), Crawls: 3, Base: srv.URL}
	got, skipped, err := h.Boards(context.Background(), "lever")
	if err != nil {
		t.Fatal(err)
	}
	want := []Board{{"lever", "acme"}, {"lever", "globex"}, {"lever", "zeta"}, {"lever", "umbrella"}, {"lever", "hooli"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if len(skipped) != 2 || !strings.Contains(skipped[0].Error(), "jobs.lever.co/* in CC-MAIN-2026-39: cluster.idx: HTTP 403") {
		t.Fatalf("skipped = %v; want both patterns of the broken snapshot", skipped)
	}
	if bytesServed > newest.cluster.Len() {
		t.Fatalf("read %d bytes in %d requests: the %d-byte cluster.idx was not searched", bytesServed, requests, newest.cluster.Len())
	}
}

type countingWriter struct {
	http.ResponseWriter
	n int
}

func (w *countingWriter) Write(p []byte) (int, error) {
	w.n += len(p)
	return w.ResponseWriter.Write(p)
}

func TestHarvesterNoCaptures(t *testing.T) {
	var crawl fakeCrawl
	crawl.block("example.com/", "example.org/")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		file := &crawl.cluster
		if strings.HasSuffix(r.URL.Path, ".gz") {
			file = &crawl.cdx
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(file.Bytes()))
	}))
	defer srv.Close()
	got, skipped, err := Harvester{Client: fetch.New(), Crawl: "CC-MAIN-2026-47", Base: srv.URL}.Boards(context.Background(), "ashby")
	if err != nil || len(got) != 0 || len(skipped) != 0 {
		t.Fatalf("got %v, skipped %v, err %v; want no boards and no error", got, skipped, err)
	}
}

func TestHarvesterAllSnapshotsFail(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "denied", http.StatusForbidden)
	}))
	defer srv.Close()
	_, _, err := Harvester{Client: fetch.New(), Crawl: "CC-MAIN-2026-47", Base: srv.URL}.Boards(context.Background(), "ashby")
	if err == nil || !strings.Contains(err.Error(), "HTTP 403") {
		t.Fatalf("got %v; want an HTTP 403 error", err)
	}
}

func TestHarvesterUnknownPlatform(t *testing.T) {
	if _, _, err := (Harvester{Client: fetch.New()}).Boards(context.Background(), "taleo"); err == nil {
		t.Fatal("want an error for a platform with no patterns")
	}
}
