package source

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"strconv"
	"strings"
	"time"

	nethtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const (
	ldMaxDepth    = 12
	ldMaxPostings = 2000
)

type ldDoc struct {
	postings  []map[string]any
	itemURLs  []string
	canonical string
	baseHref  string
}

func parseLD(body []byte) ldDoc {
	var doc ldDoc
	z := nethtml.NewTokenizer(bytes.NewReader(body))
	inLD := false
	for {
		switch z.Next() {
		case nethtml.ErrorToken:
			return doc
		case nethtml.StartTagToken, nethtml.SelfClosingTagToken:
			name, hasAttr := z.TagName()
			attrs := map[string]string{}
			for hasAttr {
				var k, v []byte
				k, v, hasAttr = z.TagAttr()
				attrs[string(k)] = string(v)
			}
			switch atom.Lookup(name) {
			case atom.Script:
				inLD = strings.Contains(strings.ToLower(attrs["type"]), "ld+json")
			case atom.Link:
				if strings.EqualFold(strings.TrimSpace(attrs["rel"]), "canonical") && doc.canonical == "" {
					doc.canonical = attrs["href"]
				}
			case atom.Base:
				if doc.baseHref == "" {
					doc.baseHref = attrs["href"]
				}
			}
		case nethtml.TextToken:
			if inLD {
				var v any
				if err := json.Unmarshal(bytes.TrimSpace(z.Text()), &v); err == nil {
					walkLD(v, 0, &doc)
				}
			}
		case nethtml.EndTagToken:
			inLD = false
		}
	}
}

func walkLD(v any, depth int, doc *ldDoc) {
	if depth > ldMaxDepth || len(doc.postings) >= ldMaxPostings {
		return
	}
	switch t := v.(type) {
	case []any:
		for _, e := range t {
			walkLD(e, depth+1, doc)
		}
	case map[string]any:
		switch {
		case hasType(t, "JobPosting"):
			doc.postings = append(doc.postings, t)
			return
		case hasType(t, "ItemList"):
			for _, e := range asList(t["itemListElement"]) {
				item, ok := e.(map[string]any)
				if !ok {
					if s, ok := e.(string); ok {
						doc.itemURLs = append(doc.itemURLs, s)
					}
					continue
				}
				if inner, ok := item["item"]; ok {
					if s, ok := inner.(string); ok {
						doc.itemURLs = append(doc.itemURLs, s)
						continue
					}
					if m, ok := inner.(map[string]any); ok && !hasType(m, "JobPosting") {
						if u := ldString(m["url"]); u != "" {
							doc.itemURLs = append(doc.itemURLs, u)
						} else if id := ldString(m["@id"]); strings.HasPrefix(id, "http") {
							doc.itemURLs = append(doc.itemURLs, id)
						}
						continue
					}
					walkLD(inner, depth+1, doc)
					continue
				}
				if hasType(item, "JobPosting") {
					walkLD(item, depth+1, doc)
				} else if u := ldString(item["url"]); u != "" {
					doc.itemURLs = append(doc.itemURLs, u)
				}
			}
			return
		}
		if g, ok := t["@graph"]; ok {
			walkLD(g, depth+1, doc)
		}
		for k, e := range t {
			if k == "@graph" || k == "@context" {
				continue
			}
			if _, nested := e.(map[string]any); nested {
				walkLD(e, depth+1, doc)
			} else if _, list := e.([]any); list {
				walkLD(e, depth+1, doc)
			}
		}
	}
}

func hasType(m map[string]any, want string) bool {
	for _, t := range asList(m["@type"]) {
		if s, ok := t.(string); ok {
			s = s[strings.LastIndexAny(s, "/:")+1:]
			if strings.EqualFold(s, want) {
				return true
			}
		}
	}
	return false
}

func asList(v any) []any {
	switch t := v.(type) {
	case nil:
		return nil
	case []any:
		return t
	default:
		return []any{t}
	}
}

func ldString(v any) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case map[string]any:
		for _, k := range []string{"name", "@value", "value"} {
			if s := ldString(t[k]); s != "" {
				return s
			}
		}
	case []any:
		for _, e := range t {
			if s := ldString(e); s != "" {
				return s
			}
		}
	}
	return ""
}

func ldIdentifier(v any) string {
	if m, ok := v.(map[string]any); ok {
		if s := ldString(m["value"]); s != "" {
			return s
		}
	}
	return ldString(v)
}

func (c *genericCrawl) postings(objs []map[string]any, page, idPage, base *url.URL, onListing bool) []RawJob {
	var out []RawJob
	now := c.now()
	for _, p := range objs {
		job, ok := mapPosting(p, page, idPage, base, onListing, now)
		if ok {
			out = append(out, job)
		}
	}
	return out
}

func mapPosting(p map[string]any, page, idPage *url.URL, base *url.URL, onListing bool, now time.Time) (RawJob, bool) {
	title := html.UnescapeString(ldString(p["title"]))
	if title == "" {
		title = html.UnescapeString(ldString(p["name"]))
	}
	if title == "" {
		return RawJob{}, false
	}
	job := RawJob{Title: title, ApplyURL: canonicalURL(page)}
	if u := ldString(p["url"]); u != "" {
		if pu, err := base.Parse(u); err == nil && (pu.Scheme == "https" || pu.Scheme == "http") {
			job.ApplyURL = canonicalURL(pu)
		}
	}
	idURL := canonicalURL(idPage)
	switch {
	case onListing && job.ApplyURL != idURL:
		job.ExternalID = GenericExternalID(job.ApplyURL)
	case onListing:
		key := ldIdentifier(p["identifier"])
		if key == "" {
			key = title + "\x00" + strings.Join(ldLocations(p), "|")
		}
		job.ExternalID = GenericExternalID(idURL, key)
	default:
		job.ExternalID = GenericExternalID(idURL)
	}

	job.Locations = ldLocations(p)
	job.Country = ldCountry(p)
	remote := false
	for _, t := range asList(p["jobLocationType"]) {
		if s, ok := t.(string); ok && strings.EqualFold(strings.TrimSpace(s), "TELECOMMUTE") {
			remote = true
		}
	}
	for _, r := range asList(p["applicantLocationRequirements"]) {
		if name := ldString(r); name != "" {
			if remote {
				job.Locations = append(job.Locations, "Remote - "+name)
			} else {
				job.Locations = append(job.Locations, name)
			}
		}
	}
	if remote {
		job.WorkplaceHint = "remote"
		if len(job.Locations) == 0 {
			job.Locations = []string{"Remote"}
		}
	}

	job.PostedAt = ldTime(ldString(p["datePosted"]), false)
	job.Deadline = ldTime(ldString(p["validThrough"]), true)
	if job.Deadline != nil && job.Deadline.Before(now) {
		return RawJob{}, false
	}
	job.SalaryText = ldSalary(p["baseSalary"])
	if job.SalaryText == "" {
		job.SalaryText = ldSalary(p["estimatedSalary"])
	}
	job.HTML = ldDescription(ldString(p["description"]))
	var types []string
	for _, t := range asList(p["employmentType"]) {
		if s, ok := t.(string); ok && strings.TrimSpace(s) != "" {
			types = append(types, strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), "_", " ")))
		}
	}
	if len(types) > 0 {
		job.HTML += "<p>Employment type: " + html.EscapeString(strings.Join(types, ", ")) + "</p>"
	}
	return job, true
}

func ldDescription(s string) string {
	if s == "" {
		return ""
	}
	if !strings.Contains(s, "<") && strings.Contains(s, "&lt;") {
		s = html.UnescapeString(s)
	}
	if !strings.Contains(s, "<") {
		return "<p>" + strings.ReplaceAll(html.EscapeString(s), "\n", "<br>") + "</p>"
	}
	return s
}

func ldLocations(p map[string]any) []string {
	var out []string
	for _, l := range asList(p["jobLocation"]) {
		var s string
		switch t := l.(type) {
		case string:
			s = t
		case map[string]any:
			s = ldAddress(t["address"])
			if s == "" {
				s = ldString(t["name"])
			}
		}
		if s = strings.TrimSpace(html.UnescapeString(s)); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func ldAddress(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []any:
		if len(t) > 0 {
			return ldAddress(t[0])
		}
	case map[string]any:
		var parts []string
		for _, k := range []string{"addressLocality", "addressRegion", "addressCountry"} {
			s := ldString(t[k])
			if s != "" && !containsFold(parts, s) {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, ", ")
	}
	return ""
}

func containsFold(list []string, s string) bool {
	for _, e := range list {
		if strings.EqualFold(e, s) {
			return true
		}
	}
	return false
}

func ldCountry(p map[string]any) string {
	for _, l := range asList(p["jobLocation"]) {
		if m, ok := l.(map[string]any); ok {
			for _, a := range asList(m["address"]) {
				if am, ok := a.(map[string]any); ok {
					if cc := ldString(am["addressCountry"]); len(cc) == 2 {
						return strings.ToUpper(cc)
					}
				}
			}
		}
	}
	return ""
}

func ldTime(s string, endOfDay bool) *time.Time {
	if s == "" {
		return nil
	}
	if t, err := time.Parse(time.DateOnly, s); err == nil {
		if endOfDay {
			t = t.Add(24*time.Hour - time.Second)
		}
		return &t
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02T15:04:05.000Z0700", "2006-01-02T15:04:05Z0700"} {
		if t, err := time.Parse(layout, s); err == nil {
			return &t
		}
	}
	return parseTime(s)
}

var ldUnits = map[string]string{"HOUR": "hour", "DAY": "day", "WEEK": "week", "MONTH": "month", "YEAR": "year"}

func ldSalary(v any) string {
	m, ok := v.(map[string]any)
	if !ok {
		if l, isList := v.([]any); isList && len(l) > 0 {
			return ldSalary(l[0])
		}
		return ""
	}
	currency := strings.ToUpper(ldString(m["currency"]))
	if currency == "" {
		return ""
	}
	var lo, hi, unit string
	switch val := m["value"].(type) {
	case map[string]any:
		lo, hi = ldString(val["minValue"]), ldString(val["maxValue"])
		if lo == "" {
			lo = ldString(val["value"])
		}
		unit = ldString(val["unitText"])
	default:
		lo = ldString(val)
	}
	if unit == "" {
		unit = ldString(m["unitText"])
	}
	if lo == "" {
		lo, hi = hi, ""
	}
	if lo == "" {
		return ""
	}
	out := fmt.Sprintf("%s %s", currency, lo)
	if hi != "" && hi != lo {
		out += fmt.Sprintf(" - %s %s", currency, hi)
	}
	if p, ok := ldUnits[strings.ToUpper(unit)]; ok {
		out += " per " + p
	}
	return out
}

func baseURL(page *url.URL, doc ldDoc) *url.URL {
	if doc.baseHref != "" {
		if b, err := page.Parse(doc.baseHref); err == nil && (b.Scheme == "https" || b.Scheme == "http") {
			return b
		}
	}
	return page
}

func (c *genericCrawl) canonicalOf(page *url.URL, doc ldDoc) *url.URL {
	if doc.canonical == "" {
		return page
	}
	cu, err := page.Parse(doc.canonical)
	if err != nil || (cu.Scheme != "https" && cu.Scheme != "http") || siteOf(cu.Hostname()) != c.site {
		return page
	}
	p := strings.TrimSuffix(cu.Path, "/")
	ancestor := cu.RawQuery == "" && (strings.HasPrefix(page.Path, p+"/") || (p == strings.TrimSuffix(page.Path, "/") && page.RawQuery != ""))
	if p == "" || p == strings.TrimSuffix(c.listing.Path, "/") || ancestor {
		return page
	}
	return cu
}
