// Package connect adds fleetdeck's MCP server to Claude apps, so their
// chats get the fleet tools without anyone editing a settings file.
package connect

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/launch"
)

const serverName = "fleetdeck"

// Entry is the command an app runs to start fleetdeck's MCP server.
type Entry struct {
	Command string   `json:"command"`
	Args    []string `json:"args"`
}

// LocalEntryFor builds the MCP server entry for CLI agents running inside the
// same OS environment as fleetdeck (Antigravity CLI, Codex CLI, Hermes, etc.).
func LocalEntryFor(as string) Entry {
	args := []string{"mcp"}
	if as != "" {
		args = append(args, "--as", as)
	}
	return Entry{Command: launch.Self(), Args: args}
}

// EntryFor builds the entry for this machine. Inside WSL the desktop app
// runs on Windows, so it reaches fleetdeck through wsl.exe.
func EntryFor(as string) Entry {
	args := []string{"mcp"}
	if as != "" {
		args = append(args, "--as", as)
	}
	if launch.IsWSL() {
		distro := os.Getenv("WSL_DISTRO_NAME")
		if distro == "" {
			distro = "Ubuntu"
		}
		return Entry{Command: "wsl.exe", Args: append([]string{"-d", distro, "--", launch.Self()}, args...)}
	}
	return Entry{Command: launch.Self(), Args: args}
}

// DesktopConfigs returns where the Claude desktop app keeps its settings on
// this machine: the folders that exist, or the usual one when none does
// yet. The Microsoft Store version keeps its own copy.
func DesktopConfigs() ([]string, error) {
	var dirs []string
	switch {
	case runtime.GOOS == "windows":
		dirs = windowsDirs(os.Getenv("APPDATA"), os.Getenv("LOCALAPPDATA"))
	case launch.IsWSL():
		app, local, err := windowsAppData()
		if err != nil {
			return nil, err
		}
		dirs = windowsDirs(app, local)
	case runtime.GOOS == "darwin":
		home, _ := os.UserHomeDir()
		dirs = []string{filepath.Join(home, "Library", "Application Support", "Claude")}
	default:
		dirs = []string{filepath.Join(userConfigDir(), "Claude")}
	}
	var found []string
	for _, d := range dirs {
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			found = append(found, filepath.Join(d, "claude_desktop_config.json"))
		}
	}
	if len(found) == 0 && len(dirs) > 0 {
		return nil, fmt.Errorf("the Claude desktop app isn't installed here (no %s)", dirs[0])
	}
	return found, nil
}

func windowsDirs(appData, localAppData string) []string {
	dirs := []string{filepath.Join(appData, "Claude")}
	if localAppData != "" {
		pkgs, _ := filepath.Glob(filepath.Join(localAppData, "Packages", "Claude_*", "LocalCache", "Roaming", "Claude"))
		dirs = append(dirs, pkgs...)
	}
	return dirs
}

// windowsAppData reads %APPDATA% and %LOCALAPPDATA% from inside WSL, as WSL
// paths.
func windowsAppData() (string, string, error) {
	if launch.FindWindowsExe("cmd.exe") == "" {
		return "", "", errors.New("can't reach Windows from WSL (cmd.exe not found)")
	}
	app := toWSL(windowsVar("APPDATA"))
	if app == "" {
		return "", "", errors.New("couldn't read the Windows APPDATA folder")
	}
	return app, toWSL(windowsVar("LOCALAPPDATA")), nil
}

// windowsVar reads a Windows environment variable from inside WSL, as
// Windows shows it ("" when it can't).
func windowsVar(v string) string {
	cmdExe := launch.FindWindowsExe("cmd.exe")
	if cmdExe == "" {
		return ""
	}
	out, err := launch.RunWindows(cmdExe, "/c", "echo", "%"+v+"%")
	if err != nil || out == "" || strings.Contains(out, "%") {
		return ""
	}
	return strings.TrimSpace(out)
}

// toWSL turns a Windows path into the same path inside WSL.
func toWSL(win string) string {
	if win == "" {
		return ""
	}
	p, err := exec.Command("wslpath", "-u", win).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(p))
}

// toWindows turns a WSL path into the path Windows apps use for it.
func toWindows(local string) string {
	p, err := exec.Command("wslpath", "-w", local).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(p))
}

// LinkFolderName is the default name of the folder that links a chat to
// this computer.
const LinkFolderName = "fleetdeck-link"

// DefaultLinkFolder is where the link folder goes: the user's home folder
// as the desktop app sees it, which is the Windows one under WSL. The app's
// folder picker opens there, and the name says what it is for.
func DefaultLinkFolder() string {
	if launch.IsWSL() {
		if home := windowsVar("USERPROFILE"); home != "" {
			return home + `\` + LinkFolderName
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, LinkFolderName)
}

// MakeLinkFolder creates the link folder (path as the user or the desktop
// app writes it) with a short note inside, and returns the path as the
// desktop app shows it.
func MakeLinkFolder(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", errors.New("no folder given")
	}
	if strings.HasPrefix(path, "~") {
		home, _ := os.UserHomeDir()
		path = filepath.Join(home, strings.TrimLeft(path[1:], `/\`))
	}
	local, shown := path, path
	if launch.IsWSL() {
		if !strings.HasPrefix(path, "/") {
			local = toWSL(path)
			if local == "" {
				return "", fmt.Errorf("can't find %s from WSL", path)
			}
		}
		if shown = toWindows(local); shown == "" {
			shown = path
		}
	}
	if err := os.MkdirAll(local, 0o755); err != nil {
		return "", err
	}
	note := filepath.Join(local, "README.txt")
	if _, err := os.Stat(note); os.IsNotExist(err) {
		_ = os.WriteFile(note, []byte(linkNote), 0o644)
	}
	return shown, nil
}

const linkNote = `This folder links a Claude chat to this computer, so the chat can use
fleetdeck from your phone or the web.

In the Claude desktop app, open the chat, choose + > Add folder, and pick
this folder. The chat can read what is in here, so keep nothing else in it.
Leave the folder where it is while chats are linked to it.
`

func userConfigDir() string {
	if d, err := os.UserConfigDir(); err == nil {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config")
}

// Desktop adds fleetdeck to the desktop app's settings file at path,
// keeping every other setting, and returns the backup's path ("" when the
// file didn't exist yet).
func Desktop(path string, e Entry) (backup string, err error) {
	settings := map[string]any{}
	b, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return "", err
	default:
		if len(strings.TrimSpace(string(b))) > 0 {
			if err := json.Unmarshal(b, &settings); err != nil {
				return "", fmt.Errorf("%s isn't valid JSON, so fleetdeck left it alone: %v", path, err)
			}
		}
		backup = path + ".before-fleetdeck"
		if err := os.WriteFile(backup, b, 0o644); err != nil {
			return "", err
		}
	}
	servers, _ := settings["mcpServers"].(map[string]any)
	if servers == nil {
		servers = map[string]any{}
	}
	servers[serverName] = e
	settings["mcpServers"] = servers
	out, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return "", err
	}
	return backup, config.WriteFileAtomic(path, append(out, '\n'), 0o644)
}

// IsConnected reports whether the settings file at path has fleetdeck.
func IsConnected(path string) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var settings struct {
		MCPServers map[string]json.RawMessage `json:"mcpServers"`
	}
	return json.Unmarshal(b, &settings) == nil && settings.MCPServers[serverName] != nil
}

// ClaudeCodeConnected reports whether Claude Code has fleetdeck for this
// user (its user-level servers live in ~/.claude.json).
func ClaudeCodeConnected() bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	return IsConnected(filepath.Join(home, ".claude.json"))
}

// ClaudeCode adds fleetdeck to Claude Code for this user, replacing an
// older entry.
func ClaudeCode(claudeBin string, as string) error {
	exec.Command(claudeBin, "mcp", "remove", "--scope", "user", serverName).Run()
	args := []string{"mcp", "add", "--scope", "user", serverName, "--", launch.Self(), "mcp"}
	if as != "" {
		args = append(args, "--as", as)
	}
	out, err := exec.Command(claudeBin, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("claude mcp add: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// AntigravityConfigPath is where Antigravity CLI keeps global MCP servers.
func AntigravityConfigPath() string {
	return filepath.Join(config.GeminiConfigDir(), "mcp_config.json")
}

// AntigravityConnected reports whether Antigravity CLI has fleetdeck configured.
func AntigravityConnected() bool {
	return IsConnected(AntigravityConfigPath())
}

// Antigravity adds fleetdeck to Antigravity's global mcp_config.json,
// keeping all other servers and settings intact.
func Antigravity(path string, e Entry) (backup string, err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	return Desktop(path, e)
}

// CodexConfigPath is where Codex CLI keeps its settings and MCP servers.
func CodexConfigPath() string {
	return filepath.Join(config.CodexDir(), "config.toml")
}

// CodexConnected reports whether a Codex config.toml file configures fleetdeck.
func CodexConnected(path string) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(b), "\n") {
		t := strings.TrimSpace(line)
		if t == "[mcp_servers."+serverName+"]" || t == `[mcp_servers."`+serverName+`"]` {
			return true
		}
	}
	return false
}

// Codex adds or updates `[mcp_servers.fleetdeck]` in Codex's config.toml,
// keeping a backup and preserving every other setting.
func Codex(path string, e Entry) (backup string, err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	var existing string
	if b, err := os.ReadFile(path); err == nil {
		existing = string(b)
		backup = path + ".before-fleetdeck"
		if err := os.WriteFile(backup, b, 0o600); err != nil {
			return "", err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	cleaned := removeTOMLSection(existing, "mcp_servers."+serverName)
	var quotedArgs []string
	for _, a := range e.Args {
		quotedArgs = append(quotedArgs, tomlQuote(a))
	}
	block := fmt.Sprintf("[mcp_servers.%s]\ncommand = %s\nargs = [%s]\n",
		serverName, tomlQuote(e.Command), strings.Join(quotedArgs, ", "))

	var out string
	cleaned = strings.TrimRight(cleaned, "\n")
	if cleaned == "" {
		out = block
	} else {
		out = cleaned + "\n\n" + block
	}
	return backup, config.WriteFileAtomic(path, []byte(out), 0o600)
}

func tomlQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func removeTOMLSection(content, section string) string {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	var out []string
	skipping := false
	h1 := "[" + section + "]"
	h2 := `[mcp_servers."` + serverName + `"]`
	sub1 := "[" + section + "."
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") && !strings.HasPrefix(t, "[[") {
			if t == h1 || t == h2 || strings.HasPrefix(t, sub1) {
				skipping = true
				continue
			}
			skipping = false
		}
		if !skipping {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}
