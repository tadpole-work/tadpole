package discover

import (
	"reflect"
	"testing"
)

func TestParseWorkdayRobots(t *testing.T) {
	tests := []struct {
		name string
		body string
		want []WorkdaySite
	}{
		{
			name: "barclays single allowed site with sitemap",
			body: "Sitemap: https://barclays.wd3.myworkdayjobs.com/External_Career_Site_Barclays/siteMap.xml\n\n" +
				"User-agent: *\nAllow: /External_Career_Site_Barclays/\nDisallow: /Private/\nDisallow: /refreshFacet/\n",
			want: []WorkdaySite{
				{Tenant: "barclays", WD: "wd3", Site: "External_Career_Site_Barclays", CrawlAllowed: true},
			},
		},
		{
			name: "deutsche bank three allowed sites",
			body: "Sitemap: https://db.wd3.myworkdayjobs.com/DBWebsite/siteMap.xml\n" +
				"Sitemap: https://db.wd3.myworkdayjobs.com/PBWebsite/siteMap.xml\n" +
				"Sitemap: https://db.wd3.myworkdayjobs.com/DWSWebsite/siteMap.xml\n\n" +
				"User-agent: *\nAllow: /DBWebsite/\nAllow: /PBWebsite/\nAllow: /DWSWebsite/\nDisallow: /refreshFacet/\n",
			want: []WorkdaySite{
				{Tenant: "db", WD: "wd3", Site: "DBWebsite", CrawlAllowed: true},
				{Tenant: "db", WD: "wd3", Site: "PBWebsite", CrawlAllowed: true},
				{Tenant: "db", WD: "wd3", Site: "DWSWebsite", CrawlAllowed: true},
			},
		},
		{
			name: "disallowed site is kept but marked not crawlable",
			body: "User-agent: *\nDisallow: /Internal_Only/\nDisallow: /refreshFacet/\n",
			want: []WorkdaySite{
				{Tenant: "acme", WD: "wd5", Site: "Internal_Only", CrawlAllowed: false},
			},
		},
		{
			name: "reserved paths are ignored",
			body: "Allow: /login/\nAllow: /talentCommunity/\nDisallow: /refreshFacet/\n",
			want: []WorkdaySite{},
		},
		{
			name: "ghost and test sites are dropped",
			body: "Allow: /Blackstone_Careers/\n" +
				"Allow: /X_GhostSite_KornFerry/\nAllow: /X-GhostSite-Reed/\n" +
				"Allow: /Marni_TEST_Site/\nAllow: /Blackstone_Campus_Careers/\n",
			want: []WorkdaySite{
				{Tenant: "blackstone", WD: "wd1", Site: "Blackstone_Careers", CrawlAllowed: true},
				{Tenant: "blackstone", WD: "wd1", Site: "Blackstone_Campus_Careers", CrawlAllowed: true},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tenant, wd := "acme", "wd5"
			if len(tt.want) > 0 {
				tenant, wd = tt.want[0].Tenant, tt.want[0].WD
			}
			got := parseWorkdayRobots(tt.body, tenant, wd)
			if len(got) == 0 && len(tt.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestWorkdaySiteBoardSlug(t *testing.T) {
	s := WorkdaySite{Tenant: "barclays", WD: "wd3", Site: "External_Career_Site_Barclays"}
	if got, want := s.BoardSlug(), "barclays/wd3/External_Career_Site_Barclays"; got != want {
		t.Errorf("BoardSlug() = %q, want %q", got, want)
	}
}

func TestSlugCandidates(t *testing.T) {
	tests := []struct {
		name string
		want []string
	}{
		{"Capital One", []string{"capitalone", "capital-one", "capital_one", "capital"}},
		{"Barclays", []string{"barclays"}},
		{"J.P. Morgan", []string{"jpmorgan", "j-p-morgan", "j_p_morgan", "j"}},
		{"Marks & Spencer", []string{"marksandspencer", "marks-and-spencer", "marks_and_spencer", "marks"}},
		{"Lloyds Banking Group", []string{
			"lloydsbankinggroup", "lloyds-banking-group", "lloyds_banking_group", "lloyds",
			"lloydsbanking", "lloyds-banking",
		}},
		{"", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := SlugCandidates(tt.name)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("SlugCandidates(%q) = %v, want %v", tt.name, got, tt.want)
			}
		})
	}
}

func TestLooksLikeName(t *testing.T) {
	yes := []string{"Deutsche Bank", "Barclays", "J.P. Morgan", "Marks & Spencer", "Capital One"}
	no := []string{"", "https://x.com", "a/b/c", "foo\tbar"}
	for _, s := range yes {
		if !looksLikeName(s) {
			t.Errorf("looksLikeName(%q) = false, want true", s)
		}
	}
	for _, s := range no {
		if looksLikeName(s) {
			t.Errorf("looksLikeName(%q) = true, want false", s)
		}
	}
}
