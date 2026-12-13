package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"tadpole.work/tadpole/internal/clients"
)

var supportedClients = []string{"claude-code", "claude-desktop", "cursor", "codex"}

func runInit(ctx context.Context, e *env, args []string) error {
	fs := e.flags("init", "[--client claude-code|claude-desktop|cursor|codex]")
	client := fs.String("client", "claude-code", "MCP client to register tadpole with: "+strings.Join(supportedClients, ", "))
	if _, err := parseInterleaved(fs, args); err != nil {
		return err
	}
	st, err := e.openStore(ctx)
	if err != nil {
		return err
	}
	added, err := seedIfEmpty(ctx, st)
	st.Close()
	if err != nil {
		return err
	}
	if added > 0 {
		fmt.Fprintf(e.stdout, "created %s with %d employers from the community seed list\n", mustHome(e), added)
	}
	exe, err := stableExecutable()
	if err != nil {
		return err
	}
	server := clients.Server{Command: exe, Args: []string{"mcp"}}
	userHome, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	switch *client {
	case "claude-code":
		return registerClaudeCode(ctx, e, server)
	case "claude-desktop":
		return registered(e, "Claude Desktop", clients.ClaudeDesktopConfig(userHome), clients.RegisterJSON(clients.ClaudeDesktopConfig(userHome), server))
	case "cursor":
		return registered(e, "Cursor", clients.CursorConfig(userHome), clients.RegisterJSON(clients.CursorConfig(userHome), server))
	case "codex":
		return registered(e, "Codex", clients.CodexConfig(userHome), clients.RegisterTOML(clients.CodexConfig(userHome), server))
	default:
		return fmt.Errorf("unknown client %q; choose one of %s", *client, strings.Join(supportedClients, ", "))
	}
}

func registered(e *env, client, path string, err error) error {
	if err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "registered tadpole with %s in %s (previous file kept as .tadpole.bak); restart %s to load it\n", client, path, client)
	return nil
}

func registerClaudeCode(ctx context.Context, e *env, server clients.Server) error {
	add := append([]string{"mcp", "add", "--scope", "user", "tadpole", "--", server.Command}, server.Args...)
	claude, err := exec.LookPath("claude")
	if err != nil {
		fmt.Fprintf(e.stdout, "Claude Code is not on PATH. Once it is installed, run:\n  claude %s\n", strings.Join(add, " "))
		return nil
	}
	_ = exec.CommandContext(ctx, claude, "mcp", "remove", "--scope", "user", "tadpole").Run()
	out, err := exec.CommandContext(ctx, claude, add...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("claude mcp add failed: %s", strings.TrimSpace(string(out)))
	}
	fmt.Fprintln(e.stdout, "registered tadpole with Claude Code; ask it to search jobs, or run /mcp to check the connection")
	return nil
}

var errTemporaryBinary = errors.New("this tadpole was started with go run; install it with go install first so clients can find it")

func stableExecutable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	if strings.Contains(exe, string(filepath.Separator)+"go-build") {
		return "", errTemporaryBinary
	}
	return exe, nil
}

func mustHome(e *env) string {
	home, err := e.home()
	if err != nil {
		return "~/.tadpole"
	}
	return home
}
