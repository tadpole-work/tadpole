package seeds

import (
	"strings"
	"testing"
)

func TestCommunitySeedsParse(t *testing.T) {
	got, err := Community()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) < 50 {
		t.Fatalf("only %d community seeds", len(got))
	}
	for _, s := range got {
		switch s.ATS {
		case "greenhouse", "lever", "ashby", "workday",
			"workable", "smartrecruiters", "teamtailor", "recruitee", "personio":
		default:
			t.Errorf("%s uses unsupported ats %q", s.Name, s.ATS)
		}
	}
}

func TestParseRejectsMissingColumns(t *testing.T) {
	if _, err := Parse(strings.NewReader("name,board_slug\nAcme,acme\n")); err == nil {
		t.Fatal("want an error for a missing ats_type column")
	}
	got, err := Parse(strings.NewReader("name,ats_type,board_slug,sectors\nAcme,lever,acme,tech;ai\n"))
	if err != nil || len(got) != 1 || len(got[0].Sectors) != 2 {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestParseOrigin(t *testing.T) {
	got, err := Parse(strings.NewReader("name,ats_type,board_slug,origin\nAcme,lever,acme,harvested\nGlobex,lever,globex,\n"))
	if err != nil || len(got) != 2 || got[0].Origin != "harvested" || got[1].Origin != "" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if _, err := Parse(strings.NewReader("name,ats_type,board_slug,origin\nAcme,lever,acme,scraped\n")); err == nil {
		t.Fatal("want an error for an unknown origin")
	}
}
