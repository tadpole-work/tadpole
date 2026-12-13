package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"tadpole.work/tadpole/internal/config"
	"tadpole.work/tadpole/internal/crawl"
	"tadpole.work/tadpole/internal/discover"
	tadpolemcp "tadpole.work/tadpole/internal/mcp"
	"tadpole.work/tadpole/internal/store"
)

const mcpTokenFile = "mcp-token"

func runMCP(ctx context.Context, e *env, args []string) error {
	fs := e.flags("mcp", "[--http 127.0.0.1:7778]")
	httpAddr := fs.String("http", "", "serve streamable HTTP on this loopback address instead of stdio")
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
	server := newMCPServer(e, st, home).MCP()
	if *httpAddr == "" {
		return server.Run(ctx, &sdk.StdioTransport{})
	}
	return serveMCPHTTP(ctx, e, server, home, *httpAddr)
}

func newMCPServer(e *env, st *store.Store, home string) *tadpolemcp.Server {
	cfg, err := config.LoadCrawl(e.getenv)
	if err != nil {
		cfg, _ = config.LoadCrawl(func(string) string { return "" })
	}
	net := newNetwork(cfg)
	return &tadpolemcp.Server{
		Store: st, Home: home, Version: version, NewRunID: crawl.NewRunID,
		Apply: newApplyKit(e, st, home).service, AgentApproval: agentApproval(e),
		Embed: func(ctx context.Context, query string) ([]byte, string, error) {
			client, err := feedClient(e, home)
			if err != nil {
				return nil, "", err
			}
			return client.Embed(ctx, query)
		},
		StartSync: func() error { return startDetached(home, "sync", []string{"sync"}) },
		Discover: func(ctx context.Context, input string) (discover.Found, error) {
			return discover.Discover(ctx, net.sources, input)
		},
		StartCrawl: func(runID string, companyIDs []string) error {
			return startCrawlProcess(home, runID, companyIDs)
		},
	}
}

func startCrawlProcess(home, runID string, companyIDs []string) error {
	args := []string{"crawl", "--run-id", runID}
	if len(companyIDs) > 0 {
		args = append(args, "--company", strings.Join(companyIDs, ","))
	}
	return startDetached(home, "crawl-"+runID, args)
}

func startDetached(home, logName string, args []string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	logDir := filepath.Join(home, "logs")
	if err := os.MkdirAll(logDir, 0o700); err != nil {
		return err
	}
	logFile, err := os.OpenFile(filepath.Join(logDir, logName+".log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, args...)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	cmd.SysProcAttr = detachedProcess()
	if err := cmd.Start(); err != nil {
		logFile.Close()
		return err
	}
	go func() {
		_ = cmd.Wait()
		logFile.Close()
	}()
	return nil
}

func serveMCPHTTP(ctx context.Context, e *env, server *sdk.Server, home, addr string) error {
	if err := requireLoopback(addr); err != nil {
		return err
	}
	token := e.getenv("TADPOLE_MCP_TOKEN")
	if token == "" {
		var err error
		if token, err = loadOrCreateSecret(filepath.Join(home, mcpTokenFile)); err != nil {
			return err
		}
	}
	srv := &http.Server{Addr: addr, Handler: tadpolemcp.HTTPHandler(server, token), ReadHeaderTimeout: 5 * time.Second}
	fmt.Fprintf(e.stderr, "tadpole MCP on http://%s/ (bearer token in %s)\n", addr, filepath.Join(home, mcpTokenFile))
	return serveUntilDone(ctx, srv)
}

func serveUntilDone(ctx context.Context, srv *http.Server) error {
	errs := make(chan error, 1)
	go func() { errs <- srv.ListenAndServe() }()
	select {
	case err := <-errs:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdown); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func requireLoopback(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("address %q: %w", addr, err)
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return fmt.Errorf("refusing to listen on %s: only loopback addresses such as 127.0.0.1 are allowed", host)
	}
	return nil
}

func loadOrCreateSecret(path string) (string, error) {
	if b, err := os.ReadFile(path); err == nil && len(strings.TrimSpace(string(b))) >= 32 {
		return strings.TrimSpace(string(b)), nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	secret := randomHex(32)
	return secret, os.WriteFile(path, []byte(secret+"\n"), 0o600)
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
