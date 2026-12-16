package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
)

const source = "https://download.geonames.org/export/dump/cities15000.zip"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	res, err := http.Get(source)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", source, res.Status)
	}
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return err
	}
	f, err := zr.Open("cities15000.txt")
	if err != nil {
		return err
	}
	defer f.Close()

	type best struct {
		country    string
		population int
	}
	byName := map[string]best{}
	lines := bufio.NewScanner(f)
	lines.Buffer(make([]byte, 1<<20), 1<<20)
	for lines.Scan() {
		cols := strings.Split(lines.Text(), "\t")
		if len(cols) < 15 {
			continue
		}
		population, _ := strconv.Atoi(cols[14])
		for _, name := range []string{cols[1], cols[2]} {
			name = strings.ToLower(strings.TrimSpace(name))
			if name == "" || strings.ContainsAny(name, "\t\n") {
				continue
			}
			if b, ok := byName[name]; !ok || population > b.population {
				byName[name] = best{cols[8], population}
			}
		}
	}
	if err := lines.Err(); err != nil {
		return err
	}
	names := make([]string, 0, len(byName))
	for name := range byName {
		names = append(names, name)
	}
	slices.Sort(names)

	out, err := os.Create("pkg/normalize/cities.tsv.gz")
	if err != nil {
		return err
	}
	defer out.Close()
	gz, err := gzip.NewWriterLevel(out, gzip.BestCompression)
	if err != nil {
		return err
	}
	for _, name := range names {
		if _, err := fmt.Fprintf(gz, "%s\t%s\n", name, byName[name].country); err != nil {
			return err
		}
	}
	return gz.Close()
}
