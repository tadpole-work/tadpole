package main

import (
	"context"
	"fmt"
	"net/http"
	"os/exec"
	"runtime"
	"time"

	"tadpole.work/tadpole/internal/config"
	"tadpole.work/tadpole/internal/crawl"
	"tadpole.work/tadpole/internal/discover"
	"tadpole.work/tadpole/internal/ui"
)

func runUI(ctx context.Context, e *env, args []string) error {
	fs := e.flags("ui", "[--port 7777] [--open]")
	port := fs.Int("port", 7777, "port on 127.0.0.1")
	open := fs.Bool("open", false, "open the dashboard in the default browser")
	noSend := fs.Bool("no-send", false, "do not send approved applications from this process")
	if _, err := parseInterleaved(fs, args); err != nil {
		return err
	}
	home, err := e.home()
	if err != nil {
		return err
	}
	st, err := e.openStore(ctx)
	if err != nil {
		return err
	}
	defer st.Close()
	if _, err := seedIfEmpty(ctx, st); err != nil {
		return err
	}
	cfg, err := config.LoadCrawl(e.getenv)
	if err != nil {
		return err
	}
	net := newNetwork(cfg)
	kit := newApplyKit(e, st, home)
	workerOn := !*noSend && kit.worker.Browser != nil
	server := &ui.Server{
		Home: home, Apply: kit.service, DailyCap: kit.worker.DailyCap, WorkerOn: workerOn,
		Store: st, Port: *port, LoginToken: randomHex(16), Session: randomHex(32), CSRF: randomHex(32),
		Log: e.logger(false), NewRunID: crawl.NewRunID,
		Discover: func(ctx context.Context, input string) (discover.Found, error) {
			return discover.Discover(ctx, net.sources, input)
		},
		StartCrawl: func(runID string, ids []string) error { return startCrawlProcess(home, runID, ids) },
	}
	handler, err := server.Handler()
	if err != nil {
		return err
	}
	addr := fmt.Sprintf("127.0.0.1:%d", *port)
	link := fmt.Sprintf("http://%s/?t=%s", addr, server.LoginToken)
	fmt.Fprintf(e.stdout, "tadpole dashboard: %s\n(the link works until tadpole ui stops)\n", link)
	if *open {
		openBrowser(link)
	}
	if workerOn {
		go kit.worker.Loop(ctx, 15*time.Second)
	}
	return serveUntilDone(ctx, &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second})
}

func openBrowser(url string) {
	name := "xdg-open"
	switch runtime.GOOS {
	case "darwin":
		name = "open"
	case "windows":
		name = "explorer"
	}
	_ = exec.Command(name, url).Start()
}
