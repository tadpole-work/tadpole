package seeds

import (
	"bytes"
	_ "embed"
	"encoding/csv"
	"fmt"
	"io"
	"strings"

	"tadpole.work/tadpole/pkg/store"
)

//go:embed companies.csv
var community []byte

var requiredColumns = []string{"name", "ats_type", "board_slug"}

func Community() ([]store.Seed, error) {
	return Parse(bytes.NewReader(community))
}

func Parse(r io.Reader) ([]store.Seed, error) {
	rows, err := csv.NewReader(r).ReadAll()
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	col := map[string]int{}
	for i, name := range rows[0] {
		col[strings.TrimSpace(name)] = i
	}
	if i, ok := col["ats"]; ok {
		if _, both := col["ats_type"]; !both {
			col["ats_type"] = i
		}
	}
	for _, name := range requiredColumns {
		if _, ok := col[name]; !ok {
			return nil, fmt.Errorf("seed file has no %q column", name)
		}
	}
	field := func(row []string, name string) string {
		i, ok := col[name]
		if !ok || i >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[i])
	}
	out := make([]store.Seed, 0, len(rows)-1)
	for n, row := range rows[1:] {
		seed := store.Seed{
			Name:       field(row, "name"),
			ATS:        field(row, "ats_type"),
			BoardSlug:  field(row, "board_slug"),
			CareersURL: field(row, "careers_url"),
			Domain:     field(row, "domain"),
			Origin:     field(row, "origin"),
		}
		if seed.Name == "" || seed.ATS == "" || seed.BoardSlug == "" {
			return nil, fmt.Errorf("seed row %d: name, ats_type and board_slug are required", n+2)
		}
		switch seed.Origin {
		case "", store.OriginCurated, store.OriginUser, store.OriginHarvested:
		default:
			return nil, fmt.Errorf("seed row %d: origin %q is not curated, user or harvested", n+2, seed.Origin)
		}
		if sectors := field(row, "sectors"); sectors != "" {
			seed.Sectors = strings.Split(sectors, ";")
		}
		out = append(out, seed)
	}
	return out, nil
}
