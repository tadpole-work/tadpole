package crawl

import (
	"context"
	"testing"
	"time"

	"tadpole.work/tadpole/pkg/config"
	"tadpole.work/tadpole/pkg/source"
)

func TestWorkdayBudgetIsSharedAcrossClusters(t *testing.T) {
	reg := NewSources(config.Crawl{HostRPS: 1000, WorkdayRPS: 20})
	wd, ok := reg["workday"].(source.Workday)
	if !ok {
		t.Fatal("workday source missing")
	}
	start := time.Now()
	for _, host := range []string{"a.wd1.myworkdayjobs.com", "b.wd3.myworkdayjobs.com", "c.wd5.myworkdayjobs.com", "d.wd12.myworkdayjobs.com"} {
		if err := wd.Wait(context.Background(), host); err != nil {
			t.Fatal(err)
		}
	}
	if elapsed := time.Since(start); elapsed < 140*time.Millisecond {
		t.Fatalf("4 waits on 4 clusters at 20 rps took %s; the budget must be shared", elapsed)
	}
}

func TestWantDetail(t *testing.T) {
	c := &Crawler{}
	if !c.wantDetail("Summer Analyst Internship 2027", "London") {
		t.Error("early-careers roles always get details")
	}
	if c.wantDetail("Senior Backend Engineer", "London") {
		t.Error("without a hook, senior roles are listed only")
	}
	c.WantDetail = func(title, location string) bool { return location == "London" }
	if !c.wantDetail("Senior Backend Engineer", "London") || c.wantDetail("Senior Backend Engineer", "Paris") {
		t.Error("the hook decides for roles outside early careers")
	}
}
