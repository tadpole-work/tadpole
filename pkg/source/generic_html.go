package source

import (
	"bytes"
	"net/url"
	"regexp"
	"strings"

	nethtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type jobLink struct {
	URL      string
	Title    string
	Location string
}

const (
	linkMaxTitle = 150
	cardMaxText  = 600
	locMaxText   = 100
)

var (
	genericAnchor = regexp.MustCompile(`(?i)^(apply( now| here| today)?|view( job| role| position| details| opening)?|see (details|job|role|more)|learn more|read more|more( info| details)?|details|find out more|open|→|›|»|>)\W*$`)
	navAnchor     = regexp.MustCompile(`(?i)^(careers?|jobs|all jobs|(see|view|browse|search)( all)?( open)? (jobs|roles|positions|openings|vacancies|opportunities)|open (roles|positions)|job search|vacancies|home|back|next|previous|benefits|our culture|life at .*|students|graduates|early careers|internships|job alerts?|sign in|log ?in|privacy.*|cookie.*)\W*$`)
	actionPrefix  = regexp.MustCompile(`(?i)^(learn more about|read more about|find out more about|more about|apply (now )?(for|to)|view (job|role|position|details)( for)?|see (details|job)( for)?)\s*[:\-–]?\s+`)
	locationAttr  = regexp.MustCompile(`(?i)(location|city|place|addresslocality|office)`)
	titleAttr     = regexp.MustCompile(`(?i)(title|name|heading|position)`)
	remoteChunk   = regexp.MustCompile(`(?i)^(fully )?(remote|hybrid)\b.{0,60}$`)
	skipTags      = map[atom.Atom]bool{atom.Script: true, atom.Style: true, atom.Noscript: true, atom.Template: true, atom.Svg: true,
		atom.Nav: true, atom.Header: true, atom.Footer: true, atom.Iframe: true, atom.Object: true}
	rawTags  = map[atom.Atom]bool{atom.Script: true, atom.Style: true, atom.Noscript: true, atom.Template: true, atom.Svg: true}
	cardTags = map[atom.Atom]bool{atom.Li: true, atom.Tr: true, atom.Article: true, atom.Div: true, atom.Section: true, atom.Dd: true}
)

func jobLinks(body []byte, base *url.URL, site string, listing *url.URL) []jobLink {
	root, err := nethtml.Parse(bytes.NewReader(body))
	if err != nil {
		return nil
	}
	var out []jobLink
	seen := map[string]int{}
	listingKey := canonicalURL(listing)
	var walk func(n *nethtml.Node)
	walk = func(n *nethtml.Node) {
		if n.Type == nethtml.ElementNode && skipTags[n.DataAtom] {
			return
		}
		if n.Type == nethtml.ElementNode && n.DataAtom == atom.A {
			if l, ok := linkFrom(n, base, site, listingKey); ok {
				if i, dup := seen[l.URL]; dup {
					if out[i].Title == "" || genericAnchor.MatchString(out[i].Title) {
						out[i].Title = l.Title
					}
					if out[i].Location == "" {
						out[i].Location = l.Location
					}
				} else {
					seen[l.URL] = len(out)
					out = append(out, l)
				}
			}
			return
		}
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			walk(ch)
		}
	}
	walk(root)
	return out
}

func linkFrom(a *nethtml.Node, base *url.URL, site, listingKey string) (jobLink, bool) {
	href := strings.TrimSpace(attr(a, "href"))
	if href == "" || strings.HasPrefix(href, "#") || strings.HasPrefix(strings.ToLower(href), "javascript:") || strings.HasPrefix(strings.ToLower(href), "mailto:") {
		return jobLink{}, false
	}
	u, err := base.Parse(href)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || siteOf(u.Hostname()) != site || !isJobURL(u) {
		return jobLink{}, false
	}
	u.Fragment = ""
	if canonicalURL(u) == listingKey {
		return jobLink{}, false
	}
	card := cardOf(a)
	title := headingIn(a)
	if title == "" {
		title = text(a)
	}
	if title == "" || len(title) > linkMaxTitle || genericAnchor.MatchString(title) {
		if t := headingIn(card); t != "" {
			title = t
		} else if t := strings.TrimSpace(attr(a, "aria-label") + attr(a, "title")); t != "" {
			title = t
		}
	}
	title = actionPrefix.ReplaceAllString(title, "")
	if len(title) > linkMaxTitle {
		title = ""
	}
	if title != "" && navAnchor.MatchString(title) {
		return jobLink{}, false
	}
	return jobLink{URL: u.String(), Title: title, Location: locationIn(card, title)}, true
}

func cardOf(a *nethtml.Node) *nethtml.Node {
	card := a
	for n := a.Parent; n != nil && n.Type == nethtml.ElementNode; n = n.Parent {
		if len(text(n)) > cardMaxText || countLinks(n) > 3 {
			break
		}
		card = n
		if cardTags[n.DataAtom] && n.DataAtom != atom.Div && n.DataAtom != atom.Section {
			break
		}
	}
	return card
}

func countLinks(n *nethtml.Node) int {
	count := 0
	var walk func(*nethtml.Node)
	walk = func(m *nethtml.Node) {
		if m.Type == nethtml.ElementNode && m.DataAtom == atom.A {
			count++
		}
		for ch := m.FirstChild; ch != nil && count <= 3; ch = ch.NextSibling {
			walk(ch)
		}
	}
	walk(n)
	return count
}

func headingIn(n *nethtml.Node) string {
	var found string
	var walk func(*nethtml.Node)
	walk = func(m *nethtml.Node) {
		if found != "" || m.Type == nethtml.ElementNode && skipTags[m.DataAtom] {
			return
		}
		if m != n && m.Type == nethtml.ElementNode {
			switch m.DataAtom {
			case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
				found = text(m)
			default:
				if titleAttr.MatchString(attr(m, "class")+" "+attr(m, "itemprop")) && !locationAttr.MatchString(attr(m, "class")) {
					found = text(m)
				}
			}
			if len(found) > linkMaxTitle {
				found = ""
			}
			if found != "" {
				return
			}
		}
		for ch := m.FirstChild; ch != nil; ch = ch.NextSibling {
			walk(ch)
		}
	}
	walk(n)
	return found
}

func locationIn(n *nethtml.Node, title string) string {
	var found, remote string
	var walk func(*nethtml.Node)
	walk = func(m *nethtml.Node) {
		if found != "" || m.Type == nethtml.ElementNode && skipTags[m.DataAtom] {
			return
		}
		if m.Type == nethtml.ElementNode {
			marks := attr(m, "class") + " " + attr(m, "itemprop") + " " + attr(m, "data-testid") + " " + attr(m, "id")
			if locationAttr.MatchString(marks) {
				if t := text(m); t != "" && t != title && len(t) <= locMaxText {
					found = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(t, "Location:"), "Location"))
					return
				}
			}
		}
		if m.Type == nethtml.TextNode && remote == "" {
			if t := strings.Join(strings.Fields(m.Data), " "); remoteChunk.MatchString(t) && t != title {
				remote = t
			}
		}
		for ch := m.FirstChild; ch != nil; ch = ch.NextSibling {
			walk(ch)
		}
	}
	walk(n)
	if found == "" {
		return remote
	}
	return found
}

func (l jobLink) usable() bool {
	return l.Title != "" && !genericAnchor.MatchString(l.Title)
}

func (l jobLink) rawJob(page *url.URL, body []byte) RawJob {
	title, loc := l.Title, l.Location
	if len(body) > 0 && (title == "" || genericAnchor.MatchString(title) || loc == "") {
		if root, err := nethtml.Parse(bytes.NewReader(body)); err == nil {
			if title == "" || genericAnchor.MatchString(title) {
				title = pageTitle(root)
			}
			if loc == "" {
				if main := findTag(root, atom.Main); main != nil {
					loc = locationIn(main, title)
				}
			}
		}
	}
	if genericAnchor.MatchString(title) {
		title = ""
	}
	canonical := canonicalURL(page)
	job := RawJob{ExternalID: GenericExternalID(canonical), Title: title, ApplyURL: canonical, Heuristic: true}
	if loc != "" {
		job.Locations = []string{loc}
		if strings.HasPrefix(strings.ToLower(loc), "remote") {
			job.WorkplaceHint = "remote"
		}
	}
	return job
}

var titleSuffix = regexp.MustCompile(`\s+[|–—-]\s+[^|–—-]{2,60}$`)

func pageTitle(root *nethtml.Node) string {
	if h := findTag(root, atom.H1); h != nil {
		if t := text(h); t != "" && len(t) <= linkMaxTitle {
			return t
		}
	}
	var og string
	var walk func(*nethtml.Node)
	walk = func(m *nethtml.Node) {
		if og != "" {
			return
		}
		if m.Type == nethtml.ElementNode && m.DataAtom == atom.Meta && attr(m, "property") == "og:title" {
			og = strings.TrimSpace(attr(m, "content"))
			return
		}
		for ch := m.FirstChild; ch != nil; ch = ch.NextSibling {
			walk(ch)
		}
	}
	walk(root)
	if og == "" {
		if t := findTag(root, atom.Title); t != nil {
			og = text(t)
		}
	}
	og = titleSuffix.ReplaceAllString(og, "")
	if len(og) > linkMaxTitle {
		return ""
	}
	return og
}

func findTag(n *nethtml.Node, a atom.Atom) *nethtml.Node {
	if n.Type == nethtml.ElementNode && n.DataAtom == a {
		return n
	}
	if n.Type == nethtml.ElementNode && rawTags[n.DataAtom] {
		return nil
	}
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		if f := findTag(ch, a); f != nil {
			return f
		}
	}
	return nil
}

func text(n *nethtml.Node) string {
	var b strings.Builder
	var walk func(*nethtml.Node)
	walk = func(m *nethtml.Node) {
		if b.Len() > cardMaxText*4 {
			return
		}
		switch {
		case m.Type == nethtml.TextNode:
			b.WriteString(m.Data)
			b.WriteByte(' ')
		case m.Type == nethtml.ElementNode && skipTags[m.DataAtom] && m.DataAtom != atom.Header:
			return
		}
		for ch := m.FirstChild; ch != nil; ch = ch.NextSibling {
			walk(ch)
		}
	}
	walk(n)
	return strings.Join(strings.Fields(b.String()), " ")
}
