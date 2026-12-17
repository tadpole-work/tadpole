package seeds

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
	"tadpole.work/tadpole/pkg/store"
)

const UserFileName = "seeds.yaml"

var CrawlableATS = []string{"greenhouse", "lever", "ashby", "workday", "workable", "smartrecruiters", "teamtailor", "recruitee", "personio", "icims", "successfactors", "oracle", "eightfold", "oleeo", "phenom", "avature", "apple", "amazon", "generic"}

type Employer struct {
	Name       string   `yaml:"name"`
	ATS        string   `yaml:"ats"`
	Board      string   `yaml:"board,omitempty"`
	CareersURL string   `yaml:"careers_url,omitempty"`
	Domain     string   `yaml:"domain,omitempty"`
	Sectors    []string `yaml:"sectors,omitempty"`
}

type file struct {
	Employers []Employer `yaml:"employers"`
}

type Loaded struct {
	Seeds        []store.Seed
	NotCrawlable []Employer
}

func UserFile(home string) string { return filepath.Join(home, UserFileName) }

func LoadUser(home string) (Loaded, error) {
	path := UserFile(home)
	body, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Loaded{}, nil
	}
	if err != nil {
		return Loaded{}, err
	}
	loaded, err := ParseYAML(bytes.NewReader(body))
	if err != nil {
		return Loaded{}, fmt.Errorf("%s: %w", path, err)
	}
	return loaded, nil
}

func ParseYAML(r io.Reader) (Loaded, error) {
	dec := yaml.NewDecoder(r)
	dec.KnownFields(true)
	var f file
	if err := dec.Decode(&f); err != nil && !errors.Is(err, io.EOF) {
		return Loaded{}, err
	}
	var out Loaded
	for i, e := range f.Employers {
		e.ATS = strings.ToLower(strings.TrimSpace(e.ATS))
		if strings.TrimSpace(e.Name) == "" || e.ATS == "" {
			return Loaded{}, fmt.Errorf("employer %d: name and ats are required", i+1)
		}
		if !slices.Contains(CrawlableATS, e.ATS) {
			out.NotCrawlable = append(out.NotCrawlable, e)
			continue
		}
		if e.ATS == "generic" && strings.TrimSpace(e.Board) == "" {
			e.Board = e.CareersURL
		}
		if strings.TrimSpace(e.Board) == "" {
			return Loaded{}, fmt.Errorf("employer %d (%s): board is required for %s", i+1, e.Name, e.ATS)
		}
		out.Seeds = append(out.Seeds, store.Seed{Name: strings.TrimSpace(e.Name), ATS: e.ATS, BoardSlug: strings.TrimSpace(e.Board),
			CareersURL: e.CareersURL, Domain: e.Domain, Sectors: e.Sectors})
	}
	return out, nil
}
