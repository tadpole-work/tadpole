package source

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/html"

	"tadpole.work/tadpole/pkg/fetch"
)

type hostWaiter interface {
	withWait(wait func(ctx context.Context, host string) error) Source
}

func WithHostWait(r Registry, wait func(ctx context.Context, host string) error) Registry {
	out := make(Registry, len(r))
	for name, src := range r {
		if w, ok := src.(hostWaiter); ok {
			src = w.withWait(wait)
		}
		out[name] = src
	}
	return out
}

func waitFor(ctx context.Context, wait func(ctx context.Context, host string) error, host string) error {
	if wait == nil {
		return nil
	}
	return wait(ctx, host)
}

func getPage(ctx context.Context, c *fetch.Client, wait func(ctx context.Context, host string) error, host, u string) (fetch.Response, error) {
	if err := waitFor(ctx, wait, host); err != nil {
		return fetch.Response{}, err
	}
	return c.GetPage(ctx, u)
}

func unexpected(res fetch.Response) (Result, error) {
	return Result{Status: StatusError, HTTPStatus: res.Status, RetryAfter: res.RetryAfter}, fmt.Errorf("unexpected HTTP %d", res.Status)
}

func rebase(origin, raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	out := origin + u.EscapedPath()
	if u.RawQuery != "" {
		out += "?" + u.RawQuery
	}
	return out
}

func notFound(res fetch.Response) Result {
	return Result{Status: StatusNotFound, HTTPStatus: res.Status}
}

func pageResult(pages []string, details map[string]string, jobs []RawJob) (Result, error) {
	raw, err := json.Marshal(map[string]any{"pages": pages, "details": details})
	if err != nil {
		return Result{Status: StatusError}, err
	}
	return Result{Status: StatusOK, HTTPStatus: http.StatusOK, Raw: raw, Jobs: jobs}, nil
}

func parseHTML(b []byte) (*html.Node, error) {
	return html.Parse(bytes.NewReader(b))
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func hasClass(n *html.Node, class string) bool {
	return n.Type == html.ElementNode && strings.Contains(" "+attr(n, "class")+" ", " "+class+" ")
}

func findAll(n *html.Node, match func(*html.Node) bool) []*html.Node {
	var out []*html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if match(n) {
			out = append(out, n)
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return out
}

func findFirst(n *html.Node, match func(*html.Node) bool) *html.Node {
	if all := findAll(n, match); len(all) > 0 {
		return all[0]
	}
	return nil
}

func ancestor(n *html.Node, match func(*html.Node) bool) *html.Node {
	for p := n.Parent; p != nil; p = p.Parent {
		if match(p) {
			return p
		}
	}
	return nil
}

func textOf(n *html.Node) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			b.WriteByte(' ')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

func innerHTML(n *html.Node) string {
	if n == nil {
		return ""
	}
	var b bytes.Buffer
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if err := html.Render(&b, c); err != nil {
			return ""
		}
	}
	return strings.TrimSpace(b.String())
}

type jobPosting struct {
	Type             any    `json:"@type"`
	Title            string `json:"title"`
	Description      string `json:"description"`
	DatePosted       string `json:"datePosted"`
	ValidThrough     string `json:"validThrough"`
	URL              string `json:"url"`
	JobLocationType  string `json:"jobLocationType"`
	JobLocationsJSON any    `json:"jobLocation"`
}

type postalAddress struct {
	Address struct {
		Locality string `json:"addressLocality"`
		Region   string `json:"addressRegion"`
		Country  any    `json:"addressCountry"`
	} `json:"address"`
}

func (p jobPosting) locations() ([]string, string) {
	var places []postalAddress
	switch v := p.JobLocationsJSON.(type) {
	case []any:
		b, _ := json.Marshal(v)
		_ = json.Unmarshal(b, &places)
	case map[string]any:
		b, _ := json.Marshal(v)
		var one postalAddress
		if json.Unmarshal(b, &one) == nil {
			places = []postalAddress{one}
		}
	}
	var out []string
	country := ""
	for _, pl := range places {
		cc := ""
		switch c := pl.Address.Country.(type) {
		case string:
			cc = c
		case map[string]any:
			cc, _ = c["name"].(string)
		}
		if len(cc) == 2 && country == "" {
			country = strings.ToUpper(cc)
		}
		if loc := joinPlace(pl.Address.Locality, pl.Address.Region, cc); loc != "" {
			out = append(out, loc)
		}
	}
	return out, country
}

func jsonLDPosting(doc *html.Node) (jobPosting, bool) {
	for _, s := range findAll(doc, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "script" && strings.Contains(attr(n, "type"), "ld+json")
	}) {
		body := strings.TrimSpace(textRaw(s))
		var p jobPosting
		if json.Unmarshal([]byte(body), &p) == nil && fmt.Sprint(p.Type) == "JobPosting" {
			return p, true
		}
		var list []jobPosting
		if json.Unmarshal([]byte(body), &list) == nil {
			for _, p := range list {
				if fmt.Sprint(p.Type) == "JobPosting" {
					return p, true
				}
			}
		}
	}
	return jobPosting{}, false
}

func textRaw(n *html.Node) string {
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.TextNode {
			b.WriteString(c.Data)
		}
	}
	return b.String()
}

func parseLooseTime(s string) *time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05.000Z0700", time.DateOnly, "01/02/2006", "Mon Jan 2 15:04:05 MST 2006", time.UnixDate} {
		if t, err := time.Parse(layout, s); err == nil {
			t = t.UTC()
			return &t
		}
	}
	return nil
}
