package discover

import (
	"context"
	"os"
	"testing"
	"time"

	"tadpole.work/tadpole/pkg/fetch"
	"tadpole.work/tadpole/pkg/source"
)

func TestLiveWorkdayResolve(t *testing.T) {
	if os.Getenv("TADPOLE_LIVE") != "1" {
		t.Skip("set TADPOLE_LIVE=1 to run the live Workday resolver test")
	}
	client := fetch.NewPublic()
	reg := source.NewRegistryWithWorkday(fetch.NewPublic(), client,
		func(ctx context.Context, h string) error { return nil },
		func(title, loc string) bool { return false })

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	found, err := DiscoverWith(ctx, reg, client, "https://nvidia.wd5.myworkdayjobs.com/NVIDIAExternalCareerSite")
	if err != nil {
		t.Fatalf("resolve failed: %v", err)
	}
	t.Logf("nvidia -> %s (%d jobs)", found.BoardSlug, found.Jobs)
}
