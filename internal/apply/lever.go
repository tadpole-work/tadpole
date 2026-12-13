package apply

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/net/html"
	"tadpole.work/tadpole/pkg/fetch"
)

var leverStandard = map[string]string{
	"name": "full_name", "email": "email", "phone": "phone", "org": "current_company", "location": "location",
	"urls[LinkedIn]": "linkedin", "urls[GitHub]": "github", "urls[Portfolio]": "website", "urls[Other]": "website",
	"resume": "resume",
}

type leverCard struct {
	Fields []struct {
		Type     string `json:"type"`
		Text     string `json:"text"`
		Required bool   `json:"required"`
		Options  []struct {
			Text string `json:"text"`
		} `json:"options"`
	} `json:"fields"`
}

func LeverFormURL(boardSlug, externalID string) string {
	return "https://jobs.lever.co/" + url.PathEscape(boardSlug) + "/" + url.PathEscape(externalID) + "/apply"
}

func prepareLever(ctx context.Context, client *fetch.Client, formURL string) (Form, error) {
	res, err := client.Get(ctx, formURL, "")
	if err != nil {
		return Form{}, err
	}
	if res.Status == http.StatusNotFound {
		return Form{}, fmt.Errorf("the posting is no longer on Lever: %w", ErrNeedsHuman)
	}
	if res.Status != http.StatusOK {
		return Form{}, fmt.Errorf("lever answered HTTP %d", res.Status)
	}
	return parseLever(res.Body, formURL)
}

type leverInput struct {
	tag, name, typ, value, label string
	required                     bool
	options                      []string
}

func parseLever(body []byte, formURL string) (Form, error) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return Form{}, err
	}
	formNode := findNode(doc, func(n *html.Node) bool { return n.Data == "form" && attr(n, "id") == "application-form" })
	if formNode == nil {
		return Form{}, fmt.Errorf("no application form on the Lever page: %w", ErrNeedsHuman)
	}
	var inputs []leverInput
	cards := map[string]leverCard{}
	var cardOrder []string
	walk(formNode, func(n *html.Node) {
		if n.Type != html.ElementNode || (n.Data != "input" && n.Data != "textarea" && n.Data != "select") {
			return
		}
		in := leverInput{tag: n.Data, name: attr(n, "name"), typ: attr(n, "type"), value: attr(n, "value"),
			required: hasAttr(n, "required"), label: questionLabel(n)}
		if in.name == "" {
			return
		}
		if strings.HasSuffix(in.name, "[baseTemplate]") {
			var card leverCard
			if json.Unmarshal([]byte(in.value), &card) == nil {
				key := strings.TrimSuffix(in.name, "[baseTemplate]")
				cards[key] = card
				cardOrder = append(cardOrder, key)
			}
			return
		}
		if n.Data == "select" {
			walk(n, func(o *html.Node) {
				if o.Type == html.ElementNode && o.Data == "option" && attr(o, "value") != "" {
					in.options = append(in.options, strings.TrimSpace(textOf(o)))
				}
			})
		}
		inputs = append(inputs, in)
	})

	form := Form{ATS: "lever", URL: formURL, Hosts: AllowedHosts("lever")}
	seen := map[string]bool{}
	for _, cardKey := range cardOrder {
		card := cards[cardKey]
		for i, f := range card.Fields {
			key := fmt.Sprintf("%s[field%d]", cardKey, i)
			field := Field{Key: key, Label: strings.TrimSpace(f.Text), Required: f.Required, Selector: attrSelector("name", key)}
			for _, o := range f.Options {
				field.Options = append(field.Options, o.Text)
			}
			switch f.Type {
			case "multiple-choice":
				field.Type = "radio"
			case "multiple-select":
				field.Type = "checkbox"
			case "dropdown":
				field.Type = "select"
			case "textarea":
				field.Type = "textarea"
			default:
				field.Type = "text"
			}
			field.Kind = classifyKind(field.Label, KindCustom)
			form.Fields = append(form.Fields, field)
			seen[key] = true
		}
	}
	for _, in := range inputs {
		if seen[in.name] || in.typ == "hidden" || in.typ == "submit" || strings.HasPrefix(in.name, "cards[") {
			continue
		}
		seen[in.name] = true
		field := Field{Key: in.name, Label: cleanLabel(in.label, in.name), Required: in.required || strings.Contains(in.label, "✱"),
			Selector: attrSelector("name", in.name), Options: in.options}
		switch {
		case in.typ == "file":
			field.Type, field.Kind = "file", KindFile
		case in.tag == "textarea":
			field.Type, field.Kind = "textarea", KindCustom
		case in.tag == "select":
			field.Type, field.Kind = "select", KindCustom
		case in.typ == "checkbox":
			field.Type, field.Kind = "checkbox", KindCustom
		case in.typ == "radio":
			field.Type, field.Kind = "radio", KindCustom
		default:
			field.Type, field.Kind = "text", KindCustom
		}
		profileKey, standard := leverStandard[in.name]
		switch {
		case standard:
			field.Profile = profileKey
			if field.Kind != KindFile {
				field.Kind = KindStandard
			}
		case strings.HasPrefix(in.name, "eeo["):
			field.Kind = KindEEO
		case strings.Contains(strings.ToLower(in.name), "consent"):
			field.Kind = KindConsent
		default:
			field.Kind = classifyKind(field.Label, field.Kind)
		}
		form.Fields = append(form.Fields, field)
	}
	sortFields(form.Fields)
	return form, nil
}

func cleanLabel(label, fallback string) string {
	label = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(label), "✱"))
	if label == "" {
		return fallback
	}
	return label
}

func questionLabel(n *html.Node) string {
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Data == "li" && strings.Contains(attr(p, "class"), "application-question") {
			if l := findNode(p, func(c *html.Node) bool { return strings.Contains(attr(c, "class"), "application-label") }); l != nil {
				return strings.Join(strings.Fields(textOf(l)), " ")
			}
			return ""
		}
	}
	return ""
}

func findNode(n *html.Node, match func(*html.Node) bool) *html.Node {
	if n.Type == html.ElementNode && match(n) {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := findNode(c, match); found != nil {
			return found
		}
	}
	return nil
}

func walk(n *html.Node, visit func(*html.Node)) {
	visit(n)
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walk(c, visit)
	}
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func hasAttr(n *html.Node, key string) bool {
	for _, a := range n.Attr {
		if a.Key == key {
			return true
		}
	}
	return false
}

func textOf(n *html.Node) string {
	var b strings.Builder
	walk(n, func(c *html.Node) {
		if c.Type == html.TextNode {
			b.WriteString(c.Data)
		}
	})
	return b.String()
}
