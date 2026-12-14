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
	cmdExe := launch.FindWindowsExe("cmd.exe")
	if cmdExe == "" {
		return "", "", errors.New("can't reach Windows from WSL (cmd.exe not found)")
	}
	read := func(v string) string {
		out, err := launch.RunWindows(cmdExe, "/c", "echo", "%"+v+"%")
		if err != nil || out == "" || strings.Contains(out, "%") {
			return ""
		}
		p, err := exec.Command("wslpath", "-u", out).Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(p))
	}
	app := read("APPDATA")
	if app == "" {
		return "", "", errors.New("couldn't read the Windows APPDATA folder")
	}
	return app, read("LOCALAPPDATA"), nil
}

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
