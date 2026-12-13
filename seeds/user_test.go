package seeds

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseYAMLSplitsCrawlableEmployers(t *testing.T) {
	loaded, err := ParseYAML(strings.NewReader(`
employers:
  - name: Cloudflare
    ats: Greenhouse
    board: cloudflare
    sectors: [tech]
  - name: Arm
    ats: workday
    board: arm/wd1/Careers
    careers_url: https://arm.wd1.myworkdayjobs.com/Careers
  - name: GCHQ
    ats: in-house
    careers_url: https://www.gchq-careers.co.uk
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Seeds) != 2 || loaded.Seeds[0].ATS != "greenhouse" || loaded.Seeds[1].BoardSlug != "arm/wd1/Careers" {
		t.Fatalf("seeds: %+v", loaded.Seeds)
	}
	if len(loaded.NotCrawlable) != 1 || loaded.NotCrawlable[0].Name != "GCHQ" {
		t.Fatalf("not crawlable: %+v", loaded.NotCrawlable)
	}
}

func TestParseYAMLRejectsMistakes(t *testing.T) {
	for name, doc := range map[string]string{
		"missing ats":   "employers:\n  - name: Runna\n    board: runna\n",
		"missing board": "employers:\n  - name: Runna\n    ats: ashby\n",
		"unknown field": "employers:\n  - name: Runna\n    ats: ashby\n    board: runna\n    slug: runna\n",
	} {
		if _, err := ParseYAML(strings.NewReader(doc)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	if loaded, err := ParseYAML(strings.NewReader("")); err != nil || len(loaded.Seeds) != 0 {
		t.Errorf("an empty file should load nothing: %+v %v", loaded, err)
	}
}

func TestLoadUserReadsTheHomeFile(t *testing.T) {
	home := t.TempDir()
	if loaded, err := LoadUser(home); err != nil || len(loaded.Seeds) != 0 {
		t.Fatalf("missing file: %+v %v", loaded, err)
	}
	if err := os.WriteFile(filepath.Join(home, UserFileName), []byte("employers:\n  - {name: Runna, ats: ashby, board: runna}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadUser(home)
	if err != nil || len(loaded.Seeds) != 1 || loaded.Seeds[0].BoardSlug != "runna" {
		t.Fatalf("got %+v %v", loaded, err)
	}
	if err := os.WriteFile(filepath.Join(home, UserFileName), []byte("employers: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadUser(home); err == nil || !strings.Contains(err.Error(), UserFileName) {
		t.Fatalf("a broken file should name itself: %v", err)
	}
}

func TestParseCSVAcceptsAnATSColumn(t *testing.T) {
	parsed, err := Parse(strings.NewReader("name,ats,board_slug\nRunna,ashby,runna\n"))
	if err != nil || len(parsed) != 1 || parsed[0].ATS != "ashby" {
		t.Fatalf("got %+v %v", parsed, err)
	}
}

func TestExampleFileParses(t *testing.T) {
	f, err := os.Open("seeds.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	loaded, err := ParseYAML(f)
	if err != nil || len(loaded.Seeds) != 3 || len(loaded.NotCrawlable) != 1 {
		t.Fatalf("got %+v %v", loaded, err)
	}
}
