package apply

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"tadpole.work/tadpole/internal/fetch"
)

type greenhouseQuestion struct {
	Required bool   `json:"required"`
	Label    string `json:"label"`
	Fields   []struct {
		Name   string `json:"name"`
		Type   string `json:"type"`
		Values []struct {
			Label string `json:"label"`
		} `json:"values"`
	} `json:"fields"`
}

type greenhouseJob struct {
	Questions         []greenhouseQuestion `json:"questions"`
	LocationQuestions []greenhouseQuestion `json:"location_questions"`
	Compliance        []struct {
		Questions []greenhouseQuestion `json:"questions"`
	} `json:"compliance"`
}

var greenhouseStandard = map[string]string{
	"first_name": "first_name", "last_name": "last_name", "email": "email", "phone": "phone",
	"resume": "resume", "cover_letter": "cover_letter",
}

var greenhouseSkipped = map[string]bool{"resume_text": true, "cover_letter_text": true}

func GreenhouseFormURL(boardSlug, externalID string) string {
	return "https://job-boards.greenhouse.io/" + url.PathEscape(boardSlug) + "/jobs/" + url.PathEscape(externalID)
}

func prepareGreenhouse(ctx context.Context, client *fetch.Client, apiBase, boardSlug, externalID string) (Form, error) {
	u := apiBase + "/v1/boards/" + url.PathEscape(boardSlug) + "/jobs/" + url.PathEscape(externalID) + "?questions=true"
	res, err := client.Get(ctx, u, "")
	if err != nil {
		return Form{}, err
	}
	if res.Status == http.StatusNotFound {
		return Form{}, fmt.Errorf("the posting is no longer on Greenhouse: %w", ErrNeedsHuman)
	}
	if res.Status != http.StatusOK {
		return Form{}, fmt.Errorf("greenhouse answered HTTP %d", res.Status)
	}
	return parseGreenhouse(res.Body, GreenhouseFormURL(boardSlug, externalID))
}

func parseGreenhouse(body []byte, formURL string) (Form, error) {
	var job greenhouseJob
	if err := json.Unmarshal(body, &job); err != nil {
		return Form{}, fmt.Errorf("parse greenhouse questions: %w", err)
	}
	form := Form{ATS: "greenhouse", URL: formURL, Hosts: AllowedHosts("greenhouse")}
	add := func(q greenhouseQuestion, kind Kind) {
		for _, f := range q.Fields {
			if f.Type == "input_hidden" || greenhouseSkipped[f.Name] {
				continue
			}
			field := Field{Key: f.Name, Label: strings.TrimSpace(q.Label), Required: q.Required,
				Selector: attrSelector("id", f.Name), Kind: kind}
			for _, v := range f.Values {
				field.Options = append(field.Options, v.Label)
			}
			switch f.Type {
			case "input_file":
				field.Type, field.Kind = "file", KindFile
			case "textarea":
				field.Type = "textarea"
			case "multi_value_single_select":
				field.Type, field.Widget = "select", "combobox"
			case "multi_value_multi_select":
				field.Type, field.Widget = "multiselect", "combobox"
			default:
				field.Type = "text"
			}
			if profileKey, ok := greenhouseStandard[f.Name]; ok {
				field.Profile = profileKey
				if field.Kind != KindFile {
					field.Kind = KindStandard
				}
			} else if field.Kind == KindCustom {
				field.Kind = classifyKind(field.Label, KindCustom)
			}
			form.Fields = append(form.Fields, field)
		}
	}
	for _, q := range job.Questions {
		add(q, KindCustom)
	}
	for _, q := range job.LocationQuestions {
		add(q, KindCustom)
	}
	for _, block := range job.Compliance {
		for _, q := range block.Questions {
			add(q, KindEEO)
		}
	}
	return form, nil
}
