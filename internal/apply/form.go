package apply

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

type Kind string

const (
	KindStandard Kind = "standard"
	KindCustom   Kind = "custom"
	KindEEO      Kind = "eeo"
	KindConsent  Kind = "consent"
	KindFile     Kind = "file"
)

type Field struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Type     string   `json:"type" jsonschema:"text, textarea, select, multiselect, radio, checkbox or file"`
	Options  []string `json:"options,omitempty"`
	Required bool     `json:"required"`
	Kind     Kind     `json:"kind"`
	Profile  string   `json:"profile,omitempty"`
	Selector string   `json:"selector"`
	Widget   string   `json:"widget,omitempty"`
}

type Form struct {
	ATS    string   `json:"ats"`
	URL    string   `json:"url"`
	Hosts  []string `json:"hosts"`
	Fields []Field  `json:"fields"`
}

var (
	ErrNeedsHuman = errors.New("this application needs a person: tadpole fills only Greenhouse, Lever and Ashby forms that need no account")
	allowedHosts  = map[string][]string{
		"greenhouse": {"job-boards.greenhouse.io", "boards.greenhouse.io", "job-boards.eu.greenhouse.io"},
		"lever":      {"jobs.lever.co", "jobs.eu.lever.co"},
		"ashby":      {"jobs.ashbyhq.com"},
	}
	consentLabel = regexp.MustCompile(`(?i)\b(agree|agreement|consent|acknowledg|arbitrat|certify|attest|privacy (policy|notice)|terms (of|and))`)
	declineLabel = regexp.MustCompile(`(?i)(decline|don.?t wish|do not wish|prefer not|not to (answer|say|disclose|self.?identify)|rather not)`)
)

func AllowedHosts(ats string) []string { return allowedHosts[ats] }

func (f Form) Hash() string {
	type shape struct {
		Key      string   `json:"k"`
		Type     string   `json:"t"`
		Options  []string `json:"o"`
		Required bool     `json:"r"`
	}
	shapes := make([]shape, len(f.Fields))
	for i, field := range f.Fields {
		shapes[i] = shape{field.Key, field.Type, field.Options, field.Required}
	}
	slices.SortFunc(shapes, func(a, b shape) int { return strings.Compare(a.Key, b.Key) })
	encoded, _ := json.Marshal(shapes)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:12])
}

func (f Form) Field(key string) (Field, bool) {
	for _, field := range f.Fields {
		if field.Key == key {
			return field, true
		}
	}
	return Field{}, false
}

func Diff(old, current Form) string {
	var added, removed []string
	for _, field := range current.Fields {
		if _, ok := old.Field(field.Key); !ok {
			added = append(added, field.Label)
		}
	}
	for _, field := range old.Fields {
		if _, ok := current.Field(field.Key); !ok {
			removed = append(removed, field.Label)
		}
	}
	parts := []string{"the employer changed the form since it was approved"}
	if len(added) > 0 {
		parts = append(parts, "new: "+strings.Join(added, "; "))
	}
	if len(removed) > 0 {
		parts = append(parts, "removed: "+strings.Join(removed, "; "))
	}
	if len(added) == 0 && len(removed) == 0 {
		parts = append(parts, "options or required fields changed")
	}
	return strings.Join(parts, ". ")
}

func classifyKind(label string, fallback Kind) Kind {
	if consentLabel.MatchString(label) {
		return KindConsent
	}
	return fallback
}

func attrSelector(attr, value string) string {
	return fmt.Sprintf(`[%s="%s"]`, attr, strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(value))
}
