package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"tadpole.work/tadpole/internal/feed"
	"tadpole.work/tadpole/internal/license"
	"tadpole.work/tadpole/internal/store"
)

const (
	defaultFeedURL  = "https://api.tadpole.work"
	keyFile         = "feed-key"
	machineFile     = "machine-id"
	lastSyncSetting = "feed_last_sync"
)

func feedClient(e *env, home string) (*feed.Client, error) {
	key := strings.TrimSpace(e.getenv("TADPOLE_KEY"))
	if key == "" {
		if b, err := os.ReadFile(filepath.Join(home, keyFile)); err == nil {
			key = strings.TrimSpace(string(b))
		}
	}
	machine, err := loadOrCreateSecret(filepath.Join(home, machineFile))
	if err != nil {
		return nil, err
	}
	base := e.getenv("TADPOLE_FEED_URL")
	if base == "" {
		base = defaultFeedURL
	}
	return &feed.Client{BaseURL: base, Key: key, MachineID: machine}, nil
}

func runSync(ctx context.Context, e *env, args []string) error {
	fs := e.flags("sync", "[--key tp_live_...]")
	key := fs.String("key", "", "save this license key and use it from now on")
	asJSON := fs.Bool("json", false, "print the result as JSON")
	if _, err := parseInterleaved(fs, args); err != nil {
		return err
	}
	home, err := e.home()
	if err != nil {
		return err
	}
	if *key != "" {
		if !strings.HasPrefix(*key, license.KeyPrefix) {
			return fmt.Errorf("license keys start with %s", license.KeyPrefix)
		}
		if err := os.MkdirAll(home, 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(home, keyFile), []byte(*key+"\n"), 0o600); err != nil {
			return err
		}
	}
	client, err := feedClient(e, home)
	if err != nil {
		return err
	}
	st, err := e.openStore(ctx)
	if err != nil {
		return err
	}
	defer st.Close()
	start := time.Now()
	res, err := client.Sync(ctx, st, func(msg string) { fmt.Fprintln(e.stderr, msg) })
	var retry *feed.RetryLater
	if errors.As(err, &retry) {
		return fmt.Errorf("%s (the feed allows one sync every 15 minutes per machine)", retry.Message)
	}
	if err != nil {
		return err
	}
	summary, _ := json.Marshal(map[string]any{"at": time.Now().UTC(), "result": res})
	_ = st.SetSetting(ctx, lastSyncSetting, string(summary))
	if *asJSON {
		return json.NewEncoder(e.stdout).Encode(res)
	}
	source := "incremental"
	if res.FromSnapshot {
		source = "snapshot"
	}
	fmt.Fprintf(e.stdout, "synced (%s) in %s: %d jobs updated, %d closed\n", source, time.Since(start).Round(time.Second), res.Upserted, res.Closed)
	return nil
}

func lastSync(ctx context.Context, st *store.Store) string {
	raw, err := st.Setting(ctx, lastSyncSetting)
	if err != nil || raw == "" {
		return ""
	}
	return raw
}
