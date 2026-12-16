package discover

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"tadpole.work/tadpole/pkg/fetch"
)

var WorkdayHosts = []string{
	"wd1", "wd3", "wd5", "wd12", "wd10",
	"wd102", "wd103", "wd105", "wd107", "wd108", "wd109", "wd501", "wd503",
}

type WorkdaySite struct {
	Tenant       string
	WD           string
	Site         string
	CrawlAllowed bool
}

func (s WorkdaySite) BoardSlug() string {
	return s.Tenant + "/" + s.WD + "/" + s.Site
}

var (
	robotsRule    = regexp.MustCompile(`(?i)^\s*(Allow|Disallow)\s*:\s*/([^/\s]+)/?\s*$`)
	robotsSitemap = regexp.MustCompile(`(?i)^\s*Sitemap\s*:\s*https?://[^/\s]+/([^/\s]+)/siteMap\.xml\s*$`)
)

var reservedWorkdaySites = map[string]bool{
	"refreshfacet": true, "talentcommunity": true, "login": true, "wday": true, "private": true,
}

var ghostSitePattern = regexp.MustCompile(`(?i)(ghost|_test_|-test-|^x[_-]|marni)`)

func ResolveWorkday(ctx context.Context, client *fetch.Client, tenant string) ([]WorkdaySite, error) {
	tenant = strings.ToLower(strings.TrimSpace(tenant))
	if tenant == "" {
		return nil, fmt.Errorf("empty tenant")
	}
	var unreachable []string
	for _, wd := range WorkdayHosts {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		sites, status, err := probeWorkdayHost(ctx, client, tenant, wd)
		switch {
		case err != nil:
			unreachable = append(unreachable, wd)
		case status == http.StatusOK && len(sites) > 0:
			return sites, nil
		}
	}
	if len(unreachable) > 0 {
		return nil, fmt.Errorf("could not reach %s to locate Workday tenant %q", strings.Join(unreachable, ", "), tenant)
	}
	return nil, fmt.Errorf("%w: no Workday career site for tenant %q", ErrNotFound, tenant)
}

func probeWorkdayHost(ctx context.Context, client *fetch.Client, tenant, wd string) ([]WorkdaySite, int, error) {
	url := "https://" + tenant + "." + wd + ".myworkdayjobs.com/robots.txt"
	res, err := client.GetText(ctx, url)
	if err != nil {
		return nil, 0, err
	}
	if res.Status != http.StatusOK {
		return nil, res.Status, nil
	}
	body := string(res.Body)
	if looksLikeHTML(body) {
		return nil, res.Status, nil
	}
	return parseWorkdayRobots(body, tenant, wd), res.Status, nil
}

func looksLikeHTML(body string) bool {
	head := strings.TrimSpace(body)
	if len(head) > 200 {
		head = head[:200]
	}
	head = strings.ToLower(head)
	return strings.HasPrefix(head, "<!doctype") || strings.HasPrefix(head, "<html")
}

func parseWorkdayRobots(body, tenant, wd string) []WorkdaySite {
	type acc struct {
		site    string
		allowed bool
	}
	order := []string{}
	byKey := map[string]*acc{}
	add := func(site string, allowed bool) {
		key := strings.ToLower(site)
		if reservedWorkdaySites[key] || ghostSitePattern.MatchString(site) {
			return
		}
		if a, ok := byKey[key]; ok {
			a.allowed = a.allowed || allowed
			return
		}
		byKey[key] = &acc{site: site, allowed: allowed}
		order = append(order, key)
	}
	for _, line := range strings.Split(body, "\n") {
		if m := robotsRule.FindStringSubmatch(line); m != nil {
			add(m[2], strings.EqualFold(m[1], "Allow"))
			continue
		}
		if m := robotsSitemap.FindStringSubmatch(line); m != nil {
			add(m[1], true)
		}
	}
	out := make([]WorkdaySite, 0, len(order))
	for _, key := range order {
		a := byKey[key]
		out = append(out, WorkdaySite{Tenant: tenant, WD: wd, Site: a.site, CrawlAllowed: a.allowed})
	}
	return out
}

func SlugCandidates(name string) []string {
	base := strings.ToLower(name)
	base = strings.ReplaceAll(base, "&", " and ")
	base = nonSlugChars.ReplaceAllString(base, " ")
	words := strings.Fields(base)
	if len(words) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	push := func(s string) {
		if s != "" && slugPattern.MatchString(s) && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	push(strings.Join(words, ""))
	push(strings.Join(words, "-"))
	push(strings.Join(words, "_"))
	push(words[0])
	stop := map[string]bool{"inc": true, "corp": true, "corporation": true, "co": true, "llc": true,
		"ltd": true, "plc": true, "group": true, "company": true, "the": true, "holdings": true}
	var kept []string
	for _, w := range words {
		if !stop[w] {
			kept = append(kept, w)
		}
	}
	if len(kept) > 0 && len(kept) < len(words) {
		push(strings.Join(kept, ""))
		push(strings.Join(kept, "-"))
	}
	return out
}

var nonSlugChars = regexp.MustCompile(`[^a-z0-9 _-]+`)
