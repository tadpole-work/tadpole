package blob

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestFSPutAndGzip(t *testing.T) {
	dir := t.TempDir()
	s := FS{Root: dir}
	gz, err := Gzip([]byte(`{"jobs":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Put(context.Background(), "raw/greenhouse/acme/2026-11-20/r1.json.gz", gz, "application/gzip"); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(filepath.Join(dir, "raw/greenhouse/acme/2026-11-20/r1.json.gz"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(zr)
	if !bytes.Equal(got, []byte(`{"jobs":[]}`)) {
		t.Fatalf("round trip = %q", got)
	}
}

func TestRejectsUnsafeKeys(t *testing.T) {
	s := FS{Root: t.TempDir()}
	for _, k := range []string{"../x", "/abs", "a//b", "raw/../../x", ""} {
		if err := s.Put(context.Background(), k, nil, ""); err == nil {
			t.Errorf("%q: want error", k)
		}
	}
}
