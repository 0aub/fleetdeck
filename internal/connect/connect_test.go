package connect

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/0aub/fleetdeck/internal/launch"
)

func TestDesktopKeepsOtherSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "claude_desktop_config.json")
	os.WriteFile(path, []byte(`{"mcpServers":{"other":{"command":"x"}},"theme":"dark"}`), 0o644)
	e := Entry{Command: "wsl.exe", Args: []string{"-d", "Ubuntu", "--", "/x/fleetdeck", "mcp"}}
	backup, err := Desktop(path, e)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(backup); string(b) != `{"mcpServers":{"other":{"command":"x"}},"theme":"dark"}` {
		t.Fatal("backup isn't the original file")
	}
	var got struct {
		MCPServers map[string]Entry `json:"mcpServers"`
		Theme      string           `json:"theme"`
	}
	b, _ := os.ReadFile(path)
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got.Theme != "dark" || got.MCPServers["other"].Command != "x" || got.MCPServers["fleetdeck"].Command != "wsl.exe" {
		t.Fatalf("settings lost or entry missing: %s", b)
	}
	if !IsConnected(path) {
		t.Fatal("IsConnected")
	}
	// running it again replaces the entry, doesn't add a second one
	if _, err := Desktop(path, Entry{Command: "fleetdeck", Args: []string{"mcp"}}); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(path)
	json.Unmarshal(b, &got)
	if len(got.MCPServers) != 2 || got.MCPServers["fleetdeck"].Command != "fleetdeck" {
		t.Fatalf("second run: %s", b)
	}
}

func TestDesktopNewAndBrokenFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "claude_desktop_config.json")
	if backup, err := Desktop(path, Entry{Command: "fleetdeck"}); err != nil || backup != "" {
		t.Fatalf("new file: %q %v", backup, err)
	}
	if !IsConnected(path) {
		t.Fatal("new file not connected")
	}
	os.WriteFile(path, []byte(`{not json`), 0o644)
	if _, err := Desktop(path, Entry{Command: "fleetdeck"}); err == nil {
		t.Fatal("broken file overwritten")
	}
	if b, _ := os.ReadFile(path); string(b) != `{not json` {
		t.Fatal("broken file changed")
	}
}

func TestMakeLinkFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "fleetdeck-link")
	shown, err := MakeLinkFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !launch.IsWSL() && shown != dir {
		t.Fatalf("shown %q, want %q", shown, dir)
	}
	if _, err := os.Stat(filepath.Join(dir, "README.txt")); err != nil {
		t.Fatal("no note in the link folder")
	}
	os.WriteFile(filepath.Join(dir, "README.txt"), []byte("mine"), 0o644)
	if _, err := MakeLinkFolder(dir); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "README.txt")); string(b) != "mine" {
		t.Fatal("a second run replaced the note")
	}
	if _, err := MakeLinkFolder(" "); err == nil {
		t.Fatal("an empty path should fail")
	}
}

func TestAntigravityAndCodexConnect(t *testing.T) {
	dir := t.TempDir()
	agyPath := filepath.Join(dir, "gemini", "config", "mcp_config.json")
	e := Entry{Command: "/usr/local/bin/fleetdeck", Args: []string{"mcp", "--as", "lead"}}
	if _, err := Antigravity(agyPath, e); err != nil {
		t.Fatal(err)
	}
	if !IsConnected(agyPath) {
		t.Fatal("Antigravity mcp_config.json not connected")
	}

	codexPath := filepath.Join(dir, "codex", "config.toml")
	initial := "model = \"gpt-5-codex\"\n\n[mcp_servers.other]\ncommand = \"npx\"\nargs = [\"-y\", \"other\"]\n"
	if err := os.MkdirAll(filepath.Dir(codexPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(codexPath, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}
	backup, err := Codex(codexPath, e)
	if err != nil || backup == "" {
		t.Fatalf("Codex connect: %q %v", backup, err)
	}
	if !CodexConnected(codexPath) {
		t.Fatal("CodexConnected returned false")
	}
	// Second run updates in place without duplicating [mcp_servers.fleetdeck].
	if _, err := Codex(codexPath, Entry{Command: "fleetdeck", Args: []string{"mcp"}}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(codexPath)
	if got := string(b); countSubstr(got, "[mcp_servers.fleetdeck]") != 1 || !containsSubstr(got, "[mcp_servers.other]") || !containsSubstr(got, `model = "gpt-5-codex"`) {
		t.Fatalf("unexpected config.toml:\n%s", got)
	}
}

func countSubstr(s, sub string) int {
	n := 0
	for i := 0; ; {
		j := indexSubstr(s[i:], sub)
		if j < 0 {
			return n
		}
		n++
		i += j + len(sub)
	}
}

func containsSubstr(s, sub string) bool { return indexSubstr(s, sub) >= 0 }

func indexSubstr(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
