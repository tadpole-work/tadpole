package clients

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var tadpole = Server{Command: "/usr/local/bin/tadpole", Args: []string{"mcp"}}

func TestRegisterJSONKeepsOtherServersAndBacksUp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "claude_desktop_config.json")
	original := `{"theme":"dark","mcpServers":{"other":{"command":"x"}}}`
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RegisterJSON(path, tadpole); err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	b, _ := os.ReadFile(path)
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	servers, _ := doc["mcpServers"].(map[string]any)
	if doc["theme"] != "dark" || servers["other"] == nil || servers["tadpole"] == nil {
		t.Fatalf("got %s", b)
	}
	if bak, _ := os.ReadFile(path + ".tadpole.bak"); string(bak) != original {
		t.Fatalf("backup = %q", bak)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RegisterJSON(path, tadpole); err == nil {
		t.Fatal("invalid JSON must not be overwritten")
	}
}

func TestRegisterTOMLReplacesOnlyItsOwnTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	before := "model = \"o4\"\n\n[mcp_servers.tadpole]\ncommand = \"/old\"\nargs = [\"mcp\"]\n\n[mcp_servers.other]\ncommand = \"y\"\n"
	if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RegisterTOML(path, tadpole); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(path)
	s := string(after)
	if strings.Contains(s, "/old") || !strings.Contains(s, `command = "/usr/local/bin/tadpole"`) ||
		!strings.Contains(s, "[mcp_servers.other]") || !strings.HasPrefix(s, "model = ") || strings.Count(s, "[mcp_servers.tadpole]") != 1 {
		t.Fatalf("got:\n%s", s)
	}
	fresh := filepath.Join(t.TempDir(), "new.toml")
	if err := RegisterTOML(fresh, tadpole); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(fresh); !strings.HasPrefix(string(b), "[mcp_servers.tadpole]") {
		t.Fatalf("fresh file: %s", b)
	}
}
