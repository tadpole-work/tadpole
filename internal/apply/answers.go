package apply

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"

	"tadpole.work/tadpole/internal/profile"
)

type Draft struct {
	Values     map[string]any `json:"values"`
	Unanswered []Field        `json:"unanswered"`
	Consents   []Field        `json:"consents"`
	Warnings   []string       `json:"warnings,omitempty"`
}

var (
	workAuthorisedLabel  = regexp.MustCompile(`(?i)(legally )?(authori[sz]ed|eligible|right) to work`)
	sponsorshipLabel     = regexp.MustCompile(`(?i)sponsor`)
	linkedInLabel        = regexp.MustCompile(`(?i)linked\s?in`)
	gitHubLabel          = regexp.MustCompile(`(?i)git\s?hub`)
	websiteLabel         = regexp.MustCompile(`(?i)\b(website|portfolio|personal site)\b`)
	ErrAnswersIncomplete = errors.New("some required questions are unanswered")
)

func Prefill(form Form, p profile.Profile, jobCountries []string) Draft {
	d := Draft{Values: map[string]any{}}
	for _, f := range form.Fields {
		if f.Kind == KindConsent {
			d.Consents = append(d.Consents, f)
			continue
		}
		if v, ok := prefillValue(f, p, jobCountries); ok {
			d.Values[f.Key] = v
			continue
		}
		if f.Kind == KindFile && f.Profile == "resume" && f.Required {
			d.Warnings = append(d.Warnings, "the form needs a CV but the profile has no tadpole.cvPath; set it with set_profile")
		}
		if f.Kind != KindEEO || f.Required {
			d.Unanswered = append(d.Unanswered, f)
		}
	}
	return d
}

func prefillValue(f Field, p profile.Profile, jobCountries []string) (any, bool) {
	text := func(s string) (any, bool) { return s, strings.TrimSpace(s) != "" }
	switch f.Profile {
	case "first_name":
		first, _ := splitName(p.Basics.Name)
		return text(first)
	case "last_name":
		_, last := splitName(p.Basics.Name)
		return text(last)
	case "full_name":
		return text(p.Basics.Name)
	case "email":
		return text(p.Basics.Email)
	case "phone":
		return text(p.Basics.Phone)
	case "location":
		return text(strings.Join(nonEmpty(p.Basics.Location.City, p.Basics.Location.Region), ", "))
	case "current_company":
		for _, w := range p.Work {
			if w.EndDate == "" {
				return text(w.Name)
			}
		}
		return nil, false
	case "resume":
		return text(p.Tadpole.CVPath)
	case "linkedin":
		return text(profileURL(p, "linkedin"))
	case "github":
		return text(profileURL(p, "github"))
	case "website":
		return text(p.Basics.URL)
	}
	switch {
	case f.Kind == KindEEO:
		if p.Tadpole.EEO == "answer" {
			return nil, false
		}
		return pickOption(f.Options, declineLabel)
	case f.Type == "text" && linkedInLabel.MatchString(f.Label):
		return text(profileURL(p, "linkedin"))
	case f.Type == "text" && gitHubLabel.MatchString(f.Label):
		return text(profileURL(p, "github"))
	case f.Type == "text" && websiteLabel.MatchString(f.Label):
		return text(p.Basics.URL)
	case isChoice(f) && sponsorshipLabel.MatchString(f.Label):
		status, ok := workStatus(p, jobCountries)
		if !ok {
			return nil, false
		}
		return pickYesNo(f.Options, status == "needs_sponsorship")
	case isChoice(f) && workAuthorisedLabel.MatchString(f.Label):
		status, ok := workStatus(p, jobCountries)
		if !ok {
			return nil, false
		}
		return pickYesNo(f.Options, status != "needs_sponsorship")
	}
	return nil, false
}

func isChoice(f Field) bool { return f.Type == "select" || f.Type == "radio" }

func workStatus(p profile.Profile, jobCountries []string) (string, bool) {
	if len(jobCountries) != 1 {
		return "", false
	}
	status, ok := p.Tadpole.WorkAuthorization[jobCountries[0]]
	return status, ok
}

func pickYesNo(options []string, yes bool) (any, bool) {
	want := regexp.MustCompile(`(?i)^\s*no\b`)
	if yes {
		want = regexp.MustCompile(`(?i)^\s*yes\b`)
	}
	return pickOption(options, want)
}

func pickOption(options []string, re *regexp.Regexp) (any, bool) {
	var matches []string
	for _, o := range options {
		if re.MatchString(o) {
			matches = append(matches, o)
		}
	}
	if len(matches) != 1 {
		return nil, false
	}
	return matches[0], true
}

func splitName(full string) (string, string) {
	parts := strings.Fields(full)
	if len(parts) < 2 {
		return full, ""
	}
	return parts[0], strings.Join(parts[1:], " ")
}

func profileURL(p profile.Profile, network string) string {
	for _, sp := range p.Basics.Profiles {
		if strings.EqualFold(sp.Network, network) || strings.Contains(strings.ToLower(sp.URL), network+".com") {
			return sp.URL
		}
	}
	return ""
}

func nonEmpty(values ...string) []string {
	var out []string
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			out = append(out, v)
		}
	}
	return out
}

type AnswerError struct {
	Problems map[string]string
}

func (e *AnswerError) Error() string {
	keys := make([]string, 0, len(e.Problems))
	for k := range e.Problems {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + ": " + e.Problems[k]
	}
	return "answers need fixing: " + strings.Join(parts, "; ")
}

func (e *AnswerError) Unwrap() error { return ErrAnswersIncomplete }

func ValidateAnswers(form Form, answers map[string]any) error {
	problems := map[string]string{}
	for key := range answers {
		f, ok := form.Field(key)
		switch {
		case !ok:
			problems[key] = "not a field on this form"
		case f.Kind == KindConsent:
			problems[key] = "consent questions are answered by the user when they approve, not by an agent"
		}
	}
	for _, f := range form.Fields {
		if f.Kind == KindConsent {
			continue
		}
		v, present := answers[f.Key]
		if !present {
			if f.Required {
				problems[f.Key] = "required: " + f.Label
			}
			continue
		}
		if problem := checkValue(f, v); problem != "" {
			problems[f.Key] = problem
		}
	}
	if len(problems) > 0 {
		return &AnswerError{Problems: problems}
	}
	return nil
}

func ValidateConsents(form Form, consents map[string]string) error {
	problems := map[string]string{}
	for _, f := range form.Fields {
		if f.Kind != KindConsent {
			continue
		}
		v, ok := consents[f.Key]
		if !ok {
			if f.Required {
				problems[f.Key] = "the user must answer: " + f.Label
			}
			continue
		}
		if problem := checkValue(f, v); problem != "" {
			problems[f.Key] = problem
		}
	}
	if len(problems) > 0 {
		return &AnswerError{Problems: problems}
	}
	return nil
}

func checkValue(f Field, v any) string {
	values, ok := asStrings(v)
	if !ok {
		return "must be a string, or a list of strings for multi-choice questions"
	}
	if f.Required && (len(values) == 0 || strings.TrimSpace(strings.Join(values, "")) == "") {
		return "required: " + f.Label
	}
	multi := f.Type == "multiselect" || f.Type == "checkbox" && len(f.Options) > 1
	if !multi && len(values) > 1 {
		return "takes one answer"
	}
	if len(f.Options) > 0 {
		for _, value := range values {
			if !slices.Contains(f.Options, value) {
				return fmt.Sprintf("%q is not one of the options: %s", value, strings.Join(f.Options, " | "))
			}
		}
	}
	if f.Type == "file" {
		for _, path := range values {
			if info, err := os.Stat(path); err != nil || info.IsDir() {
				return "file not found: " + path
			}
		}
	}
	return ""
}

func asStrings(v any) ([]string, bool) {
	switch t := v.(type) {
	case string:
		return []string{t}, true
	case []string:
		return t, true
	case []any:
		out := make([]string, 0, len(t))
		for _, item := range t {
			s, ok := item.(string)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	default:
		return nil, false
	}
}
