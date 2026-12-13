package apply

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"tadpole.work/tadpole/internal/profile"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func sampleProfile(t *testing.T) profile.Profile {
	cv := filepath.Join(t.TempDir(), "cv.pdf")
	if err := os.WriteFile(cv, []byte("%PDF"), 0o600); err != nil {
		t.Fatal(err)
	}
	return profile.Profile{
		Basics: profile.Basics{Name: "Sam Ada Example", Email: "sam@example.com", Phone: "+44 7700 900123",
			URL: "https://sam.example", Location: profile.Location{City: "London", CountryCode: "GB"},
			Profiles: []profile.SocialProfile{{Network: "LinkedIn", URL: "https://linkedin.com/in/sam"}}},
		Work:    []profile.Work{{Name: "Acme", Position: "Engineer"}},
		Tadpole: profile.Extras{CVPath: cv, WorkAuthorization: map[string]string{"US": "needs_sponsorship", "GB": "citizen"}},
	}
}

func TestParseGreenhouse(t *testing.T) {
	form, err := parseGreenhouse(fixture(t, "greenhouse_questions.json"), "https://job-boards.greenhouse.io/anthropic/jobs/5456619008")
	if err != nil {
		t.Fatal(err)
	}
	byKey := map[string]Field{}
	kinds := map[Kind]int{}
	for _, f := range form.Fields {
		byKey[f.Key] = f
		kinds[f.Kind]++
	}
	if f := byKey["first_name"]; f.Kind != KindStandard || f.Profile != "first_name" || f.Selector != `[id="first_name"]` {
		t.Fatalf("first_name: %+v", f)
	}
	if f := byKey["resume"]; f.Kind != KindFile || f.Type != "file" || !f.Required {
		t.Fatalf("resume: %+v", f)
	}
	if _, ok := byKey["resume_text"]; ok {
		t.Fatal("the paste-your-CV alternative should be skipped")
	}
	if f := byKey["question_19018752008"]; f.Kind != KindConsent {
		t.Fatalf("the arbitration agreement must be a consent question: %+v", f)
	}
	if f := byKey["question_19018743008"]; f.Kind != KindCustom || f.Type != "textarea" {
		t.Fatalf("why anthropic: %+v", f)
	}
	if kinds[KindEEO] == 0 || form.Hash() == "" || !slices.Contains(AllowedHosts("greenhouse"), "job-boards.greenhouse.io") {
		t.Fatalf("kinds %v", kinds)
	}
}

func TestPrefillGreenhouseFromProfile(t *testing.T) {
	form, _ := parseGreenhouse(fixture(t, "greenhouse_questions.json"), "u")
	p := sampleProfile(t)
	d := Prefill(form, p, []string{"US"})
	for key, want := range map[string]string{"first_name": "Sam", "last_name": "Ada Example", "email": "sam@example.com", "question_19018747008": "https://linkedin.com/in/sam"} {
		if d.Values[key] != want {
			t.Errorf("%s = %v, want %s", key, d.Values[key], want)
		}
	}
	if v, _ := d.Values["question_19018744008"].(string); !strings.HasPrefix(v, "Yes") {
		t.Errorf("needs sponsorship in the US, so the sponsorship question should be Yes, got %v", v)
	}
	if v := d.Values["veteran_status"]; v != "I don't wish to answer" {
		t.Errorf("EEO should default to declining, got %v", v)
	}
	if len(d.Consents) != 2 {
		t.Errorf("want the two arbitration consents, got %d", len(d.Consents))
	}
	for _, f := range d.Unanswered {
		if f.Kind == KindStandard {
			t.Errorf("standard field left unanswered: %+v", f)
		}
	}
	gb := Prefill(form, p, []string{"GB"})
	if v, _ := gb.Values["question_19018744008"].(string); !strings.HasPrefix(v, "No") {
		t.Errorf("a GB citizen needs no sponsorship in GB, got %v", v)
	}
}

func TestParseLever(t *testing.T) {
	form, err := parseLever(fixture(t, "lever_apply.html"), "https://jobs.lever.co/palantir/x/apply")
	if err != nil {
		t.Fatal(err)
	}
	byKey := map[string]Field{}
	for _, f := range form.Fields {
		byKey[f.Key] = f
	}
	for key, profileKey := range map[string]string{"name": "full_name", "email": "email", "urls[LinkedIn]": "linkedin", "resume": "resume"} {
		if f := byKey[key]; f.Profile != profileKey {
			t.Errorf("%s: %+v", key, f)
		}
	}
	var radios, custom int
	for _, f := range form.Fields {
		if strings.HasPrefix(f.Key, "cards[") {
			custom++
			if f.Type == "radio" && len(f.Options) >= 2 {
				radios++
			}
		}
	}
	if custom < 8 || radios < 3 {
		t.Fatalf("cards: %d custom, %d radios", custom, radios)
	}
	if !byKey["name"].Required || form.Fields[0].Kind != KindStandard {
		t.Fatalf("name: %+v, first field %+v", byKey["name"], form.Fields[0])
	}
}

func TestValidateAnswers(t *testing.T) {
	form := Form{Fields: []Field{
		{Key: "why", Label: "Why us?", Type: "textarea", Required: true, Kind: KindCustom},
		{Key: "auth", Label: "Authorised?", Type: "select", Options: []string{"Yes", "No"}, Required: true, Kind: KindCustom},
		{Key: "langs", Label: "Languages", Type: "checkbox", Options: []string{"English", "French"}, Kind: KindCustom},
		{Key: "terms", Label: "I agree", Type: "checkbox", Options: []string{"I agree"}, Required: true, Kind: KindConsent},
	}}
	var ae *AnswerError
	err := ValidateAnswers(form, map[string]any{"auth": "Maybe", "terms": "I agree", "nope": "x"})
	if !errors.As(err, &ae) || len(ae.Problems) != 4 || !errors.Is(err, ErrAnswersIncomplete) {
		t.Fatalf("want 4 problems (why missing, bad option, consent by agent, unknown key), got %v", err)
	}
	if err := ValidateAnswers(form, map[string]any{"why": "Because", "auth": "Yes", "langs": []any{"English", "French"}}); err != nil {
		t.Fatal(err)
	}
	if err := ValidateConsents(form, map[string]string{}); err == nil {
		t.Fatal("a required consent must be answered by the user")
	}
	if err := ValidateConsents(form, map[string]string{"terms": "I agree"}); err != nil {
		t.Fatal(err)
	}
}
