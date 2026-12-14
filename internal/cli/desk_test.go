package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestWriteDesk(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "desk")
	if err := writeDesk(dir, "/bin/fleetdeck"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "CLAUDE.md"))
	if !strings.Contains(string(b), "fleet_board") || strings.Contains(string(b), "—") {
		t.Fatal("desk instructions missing the tools, or contain an em dash")
	}
	var mcp struct {
		MCPServers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	b, _ = os.ReadFile(filepath.Join(dir, "fleetdeck-mcp.json"))
	if err := json.Unmarshal(b, &mcp); err != nil || mcp.MCPServers["fleetdeck"].Command != "/bin/fleetdeck" {
		t.Fatalf("mcp config: %s", b)
	}
	b, _ = os.ReadFile(filepath.Join(dir, "fleetdeck-settings.json"))
	if !strings.Contains(string(b), `"mcp__fleetdeck"`) {
		t.Fatalf("settings: %s", b)
	}
	if _, err := os.Stat(filepath.Join(dir, ".mcp.json")); err == nil {
		t.Fatal("a project .mcp.json would wait for approval")
	}
	args := strings.Join(deskArgs(dir), " ")
	if !strings.Contains(args, "--mcp-config "+filepath.Join(dir, "fleetdeck-mcp.json")) || !strings.Contains(args, "--settings ") {
		t.Fatalf("desk args: %s", args)
	}
	os.WriteFile(filepath.Join(dir, "CLAUDE.local.md"), []byte("mine"), 0o644)
	if err := writeDesk(dir, "/bin/fleetdeck"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "CLAUDE.local.md")); string(b) != "mine" {
		t.Fatal("a second run touched CLAUDE.local.md")
	}
}

func TestTrustFolderKeepsSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, ".claude.json")
	os.WriteFile(path, []byte(`{"theme":"dark","projects":{"/other":{"allowedTools":["x"]}}}`), 0o600)
	if err := trustFolder("/desk"); err != nil {
		t.Fatal(err)
	}
	var all map[string]any
	b, _ := os.ReadFile(path)
	json.Unmarshal(b, &all)
	projects := all["projects"].(map[string]any)
	if all["theme"] != "dark" || projects["/other"] == nil {
		t.Fatalf("other settings lost: %s", b)
	}
	if projects["/desk"].(map[string]any)["hasTrustDialogAccepted"] != true {
		t.Fatalf("desk not trusted: %s", b)
	}
	if err := trustFolder("/desk"); err != nil {
		t.Fatal(err)
	}
	os.Remove(path)
	if err := trustFolder("/desk"); err == nil {
		t.Fatal("no settings file should be reported")
	}
}

func TestNewSessionID(t *testing.T) {
	id, err := newSessionID()
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(id) {
		t.Fatalf("bad id %q", id)
	}
}
