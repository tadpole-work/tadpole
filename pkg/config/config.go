package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Getenv func(string) string

type Crawl struct {
	Interval    time.Duration
	Concurrency int
	HostRPS     float64
	WorkdayRPS  float64

	ProxyURL  string
	ChromeURL string
}

type Serve struct {
	Addr       string
	AdminToken string
	Scheduled  bool
}

const minAdminTokenLength = 16

func Home(getenv Getenv) (string, error) {
	if dir := getenv("TADPOLE_HOME"); dir != "" {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".tadpole"), nil
}

func DBPath(home string) string { return filepath.Join(home, "tadpole.db") }

func RawDir(home string) string { return filepath.Join(home, "raw") }

func LoadCrawl(getenv Getenv) (Crawl, error) {
	var c Crawl
	var errs []error
	var err error
	if c.Interval, err = time.ParseDuration(or(getenv("CRAWL_INTERVAL"), "3h")); err != nil {
		errs = append(errs, fmt.Errorf("CRAWL_INTERVAL: %w", err))
	}
	if c.Concurrency, err = strconv.Atoi(or(getenv("CRAWL_CONCURRENCY"), "16")); err != nil || c.Concurrency < 1 {
		errs = append(errs, errors.New("CRAWL_CONCURRENCY must be a positive integer"))
	}
	if c.HostRPS, err = strconv.ParseFloat(or(getenv("CRAWL_HOST_RPS"), "2"), 64); err != nil || c.HostRPS <= 0 {
		errs = append(errs, errors.New("CRAWL_HOST_RPS must be a positive number"))
	}
	if c.WorkdayRPS, err = strconv.ParseFloat(or(getenv("CRAWL_WORKDAY_RPS"), "0.5"), 64); err != nil || c.WorkdayRPS <= 0 {
		errs = append(errs, errors.New("CRAWL_WORKDAY_RPS must be a positive number"))
	}
	c.ProxyURL = getenv("WORKDAY_PROXY_URL")
	if c.ChromeURL = strings.TrimSpace(getenv("TADPOLE_CHROME_URL")); c.ChromeURL != "" {
		if u, err := url.Parse(c.ChromeURL); err != nil || u.Host == "" || !slices.Contains([]string{"ws", "wss", "http", "https"}, u.Scheme) {
			errs = append(errs, errors.New("TADPOLE_CHROME_URL must be a ws:// or http:// DevTools address, like ws://chrome:9222"))
		}
	}
	return c, errors.Join(errs...)
}

func LoadServe(getenv Getenv) (Serve, error) {
	s := Serve{Addr: or(getenv("CRAWLER_ADDR"), ":8081"), AdminToken: getenv("CRAWLER_ADMIN_TOKEN")}
	var errs []error
	var err error
	if s.Scheduled, err = strconv.ParseBool(or(getenv("CRAWL_ENABLED"), "true")); err != nil {
		errs = append(errs, fmt.Errorf("CRAWL_ENABLED: %w", err))
	}
	if len(s.AdminToken) < minAdminTokenLength {
		errs = append(errs, fmt.Errorf("CRAWLER_ADMIN_TOKEN must be at least %d characters", minAdminTokenLength))
	}
	return s, errors.Join(errs...)
}

func or(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
