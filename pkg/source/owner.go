package source

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/html"

	"tadpole.work/tadpole/pkg/fetch"
)

type Owner struct {
	Name  string
	Site  string
	Hosts []string
}

func (o *Owner) setSite(raw string) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if !validHostname(host) {
		return
	}
	o.Site = host
	if !slices.Contains(o.Hosts, o.Site) {
		o.Hosts = append(o.Hosts, o.Site)
	}
}

func embedded[T any](body []byte, key string) (T, bool) {
	var v T
	_, after, found := strings.Cut(string(body), key)
	return v, found && json.NewDecoder(strings.NewReader(after)).Decode(&v) == nil
}

type OwnerFinder interface {
	Owner(ctx context.Context, slug string) (Owner, error)
}

var ownerURL = regexp.MustCompile(`(?i)https?:(?:\\?/){2}([a-z0-9][a-z0-9.-]*\.[a-z]{2,})`)

func ownerBody(ctx context.Context, c *fetch.Client, u string, page bool) ([]byte, error) {
	get := c.Get
	if page {
		get = func(ctx context.Context, u, _ string) (fetch.Response, error) { return c.GetPage(ctx, u) }
	}
	res, err := get(ctx, u, "")
	if err != nil {
		return nil, err
	}
	if res.Status != http.StatusOK {
		return nil, fmt.Errorf("%s answered HTTP %d", hostOf(u), res.Status)
	}
	return res.Body, nil
}

func hostsIn(text string) []string {
	var out []string
	for _, m := range ownerURL.FindAllStringSubmatch(text, -1) {
		if h := strings.ToLower(strings.TrimSuffix(m[1], ".")); !slices.Contains(out, h) {
			out = append(out, h)
		}
	}
	return out
}

func pageOwner(ctx context.Context, c *fetch.Client, u string) (Owner, error) {
	body, err := ownerBody(ctx, c, u, true)
	if err != nil {
		return Owner{}, err
	}
	return parsePageOwner(body)
}

func parsePageOwner(body []byte) (Owner, error) {
	doc, err := html.Parse(strings.NewReader(string(body)))
	if err != nil {
		return Owner{}, err
	}
	var name, site string
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "title":
				if name == "" {
					name = strings.TrimSpace(textOf(n))
				}
			case "meta":
				if attr(n, "property") == "og:site_name" {
					site = strings.TrimSpace(attr(n, "content"))
				}
			}
		}
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			walk(ch)
		}
	}
	walk(doc)
	if site != "" {
		name = site
	}
	return Owner{Name: name, Hosts: hostsIn(string(body))}, nil
}

func hostedPage(base, api, page string) string {
	if base == api {
		return page
	}
	return base
}

func (g Greenhouse) Owner(ctx context.Context, slug string) (Owner, error) {
	body, err := ownerBody(ctx, g.Client, g.BaseURL+"/v1/boards/"+url.PathEscape(slug), false)
	if err != nil {
		return Owner{}, err
	}
	b, err := decode[struct {
		Name    string `json:"name"`
		Content string `json:"content"`
	}](body)
	if err != nil {
		return Owner{}, err
	}
	o := Owner{Name: b.Name, Hosts: hostsIn(html.UnescapeString(b.Content))}
	page, err := ownerBody(ctx, g.Client, hostedPage(g.BaseURL, "https://boards-api.greenhouse.io", "https://job-boards.greenhouse.io")+"/"+url.PathEscape(slug), true)
	if err != nil {
		return o, nil
	}
	if logo, ok := embedded[struct {
		Href string `json:"href"`
	}](page, `"logo":`); ok {
		o.setSite(logo.Href)
	}
	return o, nil
}

func (l Lever) Owner(ctx context.Context, slug string) (Owner, error) {
	return pageOwner(ctx, l.Client, hostedPage(l.BaseURL, "https://api.lever.co", "https://jobs.lever.co")+"/"+url.PathEscape(slug))
}

func (a Ashby) Owner(ctx context.Context, slug string) (Owner, error) {
	body, err := ownerBody(ctx, a.Client, hostedPage(a.BaseURL, "https://api.ashbyhq.com", "https://jobs.ashbyhq.com")+"/"+url.PathEscape(slug), true)
	if err != nil {
		return Owner{}, err
	}
	o, err := parsePageOwner(body)
	if err != nil {
		return Owner{}, err
	}
	if org, ok := embedded[struct {
		Name          string `json:"name"`
		PublicWebsite string `json:"publicWebsite"`
	}](body, `"organization":`); ok {
		if name := strings.TrimSpace(org.Name); name != "" {
			o.Name = name
		}
		o.setSite(org.PublicWebsite)
	}
	return o, nil
}

func (w Workable) Owner(ctx context.Context, slug string) (Owner, error) {
	body, err := ownerBody(ctx, w.Client, w.BaseURL+"/api/v1/accounts/"+url.PathEscape(slug), false)
	if err != nil {
		return Owner{}, err
	}
	b, err := decode[struct {
		Name string `json:"name"`
		URL  string `json:"url"`
	}](body)
	if err != nil {
		return Owner{}, err
	}
	return Owner{Name: b.Name, Hosts: hostsIn(b.URL)}, nil
}

func (r Recruitee) Owner(ctx context.Context, slug string) (Owner, error) {
	if !validSubdomain(slug) {
		return Owner{}, fmt.Errorf("recruitee slug %q is not a subdomain", slug)
	}
	body, err := ownerBody(ctx, r.Client, r.origin(slug)+"/api/offers/", false)
	if err != nil {
		return Owner{}, err
	}
	b, err := decode[struct {
		Offers []struct {
			CompanyName string `json:"company_name"`
			CareersURL  string `json:"careers_url"`
		} `json:"offers"`
	}](body)
	if err != nil {
		return Owner{}, err
	}
	var out Owner
	for _, o := range b.Offers {
		if out.Name == "" {
			out.Name = o.CompanyName
		}
		for _, h := range hostsIn(o.CareersURL) {
			if !slices.Contains(out.Hosts, h) {
				out.Hosts = append(out.Hosts, h)
			}
		}
	}
	return out, nil
}

func (t Teamtailor) Owner(ctx context.Context, slug string) (Owner, error) {
	if !validSubdomain(slug) && !validHostname(slug) {
		return Owner{}, fmt.Errorf("teamtailor board %q is neither a subdomain nor a careers hostname", slug)
	}
	return pageOwner(ctx, t.Client, t.origin(slug)+"/")
}

func (p Personio) Owner(ctx context.Context, slug string) (Owner, error) {
	if !validSubdomain(slug) {
		return Owner{}, fmt.Errorf("personio slug %q is not a subdomain", slug)
	}
	return pageOwner(ctx, p.Client, p.origin(slug)+"/")
}
