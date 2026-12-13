package apply

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"tadpole.work/tadpole/internal/fetch"
)

func firstPosting(t *testing.T, client *fetch.Client, listURL string, pick func([]byte) string) string {
	t.Helper()
	res, err := client.Get(context.Background(), listURL, "")
	if err != nil || res.Status != 200 {
		t.Fatalf("%s: %v %d", listURL, err, res.Status)
	}
	id := pick(res.Body)
	if id == "" {
		t.Fatalf("%s listed no postings", listURL)
	}
	return id
}

func TestLiveFormsStillParse(t *testing.T) {
	if os.Getenv("TADPOLE_LIVE") != "1" {
		t.Skip("set TADPOLE_LIVE=1 to read live application forms; nothing is filled or sent")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	client := fetch.New()
	preparer := Preparer{Client: client}
	if chrome, err := FindChrome(); err == nil {
		preparer.Browser = RodBrowser{ChromePath: chrome, Headless: true}
	}
	boards := []struct {
		ats, slug, list string
		pick            func([]byte) string
		wantProfile     []string
	}{
		{"greenhouse", "anthropic", "https://boards-api.greenhouse.io/v1/boards/anthropic/jobs", func(b []byte) string {
			var v struct{ Jobs []struct{ ID int64 } }
			_ = json.Unmarshal(b, &v)
			if len(v.Jobs) == 0 {
				return ""
			}
			return jsonNumber(v.Jobs[0].ID)
		}, []string{"first_name", "email", "resume"}},
		{"lever", "palantir", "https://api.lever.co/v0/postings/palantir?mode=json&limit=1", func(b []byte) string {
			var v []struct{ ID string }
			_ = json.Unmarshal(b, &v)
			if len(v) == 0 {
				return ""
			}
			return v[0].ID
		}, []string{"full_name", "email", "resume"}},
		{"ashby", "elevenlabs", "https://api.ashbyhq.com/posting-api/job-board/elevenlabs", func(b []byte) string {
			var v struct{ Jobs []struct{ ID string } }
			_ = json.Unmarshal(b, &v)
			if len(v.Jobs) == 0 {
				return ""
			}
			return v.Jobs[0].ID
		}, []string{"full_name", "email", "resume"}},
	}
	for _, b := range boards {
		t.Run(b.ats, func(t *testing.T) {
			if b.ats == "ashby" && preparer.Browser == nil {
				t.Skip("Chrome is not installed")
			}
			form, err := preparer.Prepare(ctx, b.ats, b.slug, firstPosting(t, client, b.list, b.pick))
			if err != nil {
				t.Fatal(err)
			}
			found := map[string]bool{}
			for _, f := range form.Fields {
				found[f.Profile] = true
			}
			for _, p := range b.wantProfile {
				if !found[p] {
					t.Errorf("%s form no longer exposes %s; the markup may have changed", b.ats, p)
				}
			}
		})
	}
}

func jsonNumber(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}
