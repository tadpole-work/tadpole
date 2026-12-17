package config

import (
	"strings"
	"testing"
)

func TestChromeURL(t *testing.T) {
	env := func(v string) Getenv {
		return func(k string) string {
			if k == "TADPOLE_CHROME_URL" {
				return v
			}
			return ""
		}
	}
	if c, err := LoadCrawl(env("")); err != nil || c.ChromeURL != "" {
		t.Fatalf("unset: %+v, %v", c, err)
	}
	if c, err := LoadCrawl(env(" ws://chrome:9222 ")); err != nil || c.ChromeURL != "ws://chrome:9222" {
		t.Fatalf("ws: %+v, %v", c, err)
	}
	if _, err := LoadCrawl(env("chrome:9222")); err == nil || !strings.Contains(err.Error(), "TADPOLE_CHROME_URL") {
		t.Fatalf("a bare host should fail: %v", err)
	}
}
