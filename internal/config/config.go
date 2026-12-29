// Package config holds fleetdeck's settings for this machine and where its
// files live on each operating system.
package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Sharing modes: what this machine publishes to the hub.
const (
	ShareFull   = "full"   // state plus the latest replies
	ShareStatus = "status" // state only, no conversation text leaves the machine
)

// Config is fleetdeck's settings for one machine. It is stored as
// config.json in Dir().
type Config struct {
	// Machine is this machine's name on the board. Defaults to the hostname.
	Machine string `json:"machine"`
	// Hub is the private GitHub repo shared by all machines, "owner/repo".
	Hub string `json:"hub,omitempty"`
	// Sharing is ShareFull or ShareStatus.
	Sharing string `json:"sharing"`
	// ProjectColors maps a project name to its color, "#RRGGBB". Colors are
	// handed out on first sight and kept, so a project keeps its color.
	ProjectColors map[string]string `json:"project_colors,omitempty"`
	// Pinned lists projects whose color you chose yourself; they keep it
	// when two projects would share one.
	Pinned []string `json:"pinned_colors,omitempty"`
	// RecentDays limits discovery to sessions active in the last N days.
	RecentDays int `json:"recent_days"`
	// RecentDaysSet means the user chose RecentDays; otherwise a new
	// default replaces the old one.
	RecentDaysSet bool `json:"recent_days_set,omitempty"`

	// TimeZone is the IANA zone (like "Europe/London") for times in
	// STATUS.md; empty means this machine's own zone.
	TimeZone string `json:"time_zone,omitempty"`

	// LinkFolder is the folder chats are linked to so they can use this
	// computer's fleetdeck tools, as the desktop app shows its path.
	LinkFolder string `json:"link_folder,omitempty"`

	// Launch is how managed sessions are opened: LaunchTabs (a terminal tab
	// per session, with Remote Control) or LaunchBackground (Claude Code's
	// background sessions).
	Launch string `json:"launch"`
	// ClaudeBin is the claude program; empty means the one on PATH.
	ClaudeBin string `json:"claude_bin,omitempty"`
	// ClaudeArgs are extra flags for every managed session, e.g.
	// ["--permission-mode", "auto"].
	ClaudeArgs []string `json:"claude_args,omitempty"`
	// CodexBin is the codex program; empty means the one on PATH.
	CodexBin string `json:"codex_bin,omitempty"`
	// CodexArgs are extra flags for managed Codex sessions.
	CodexArgs []string `json:"codex_args,omitempty"`
	// AgyBin is the Antigravity CLI (agy) program; empty means the one on PATH.
	AgyBin string `json:"agy_bin,omitempty"`
	// AgyArgs are extra flags for managed Antigravity sessions.
	AgyArgs []string `json:"agy_args,omitempty"`
	// ListenAddr is the default address for `fleetdeck serve` (127.0.0.1:8420 when empty).
	ListenAddr string `json:"listen_addr,omitempty"`
	// RestoreMessage is sent to a session fleetdeck brings back after a
	// crash or restart, so it picks up its work.
	RestoreMessage string `json:"restore_message"`
	// RelayModel is the model for the small runs that deliver messages.
	RelayModel string `json:"relay_model,omitempty"`
	// TerminalWindow names the Windows Terminal window that holds the tabs.
	TerminalWindow string `json:"terminal_window,omitempty"`
	// SkipClaudeUpdate stops `fleetdeck up` from running `claude update`
	// (at most every 12 hours) before it opens sessions.
	SkipClaudeUpdate bool `json:"skip_claude_update,omitempty"`
}

// Launch modes.
const (
	LaunchTabs       = "tabs"
	LaunchBackground = "background"
)

// DefaultRestoreMessage is the message a restored session gets.
const DefaultRestoreMessage = "fleetdeck restarted this session. Read your newest messages and carry on with your current task."

// Dir is the folder for fleetdeck's own files on this machine:
// FLEETDECK_HOME if set, otherwise the OS config folder plus "fleetdeck"
// (~/.config/fleetdeck, ~/Library/Application Support/fleetdeck, %AppData%\fleetdeck).
func Dir() string {
	if d := os.Getenv("FLEETDECK_HOME"); d != "" {
		return d
	}
	if d, err := os.UserConfigDir(); err == nil {
		return filepath.Join(d, "fleetdeck")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".fleetdeck")
}

// ClaudeDir is Claude Code's data folder: CLAUDE_CONFIG_DIR if set,
// otherwise ~/.claude.
func ClaudeDir() string {
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude")
}

// CodexDir is Codex CLI's data folder: CODEX_HOME if set, otherwise
// ~/.codex (or isolated next to CLAUDE_CONFIG_DIR when set in tests).
func CodexDir() string {
	if d := os.Getenv("CODEX_HOME"); d != "" {
		return d
	}
	if c := os.Getenv("CLAUDE_CONFIG_DIR"); c != "" {
		return filepath.Join(filepath.Dir(c), ".codex")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".codex")
}

// AgyDir is Antigravity CLI's data folder: ANTIGRAVITY_HOME if set,
// otherwise ~/.gemini/antigravity-cli (or isolated next to CLAUDE_CONFIG_DIR).
func AgyDir() string {
	if d := os.Getenv("ANTIGRAVITY_HOME"); d != "" {
		return d
	}
	if c := os.Getenv("CLAUDE_CONFIG_DIR"); c != "" {
		return filepath.Join(filepath.Dir(c), ".antigravity-cli")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".gemini", "antigravity-cli")
}

// GeminiConfigDir is Antigravity's global config folder: GEMINI_CONFIG_DIR
// if set, otherwise ~/.gemini/config.
func GeminiConfigDir() string {
	if d := os.Getenv("GEMINI_CONFIG_DIR"); d != "" {
		return d
	}
	if c := os.Getenv("CLAUDE_CONFIG_DIR"); c != "" {
		return filepath.Join(filepath.Dir(c), ".gemini", "config")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".gemini", "config")
}

// Path is the config file's location.
func Path() string { return filepath.Join(Dir(), "config.json") }

// Default returns the settings a new machine starts with.
// DefaultRecentDays is how far back closed sessions are listed.
const DefaultRecentDays = 30

func Default() Config {
	host, _ := os.Hostname()
	host = strings.ToLower(strings.TrimSpace(host))
	if i := strings.IndexByte(host, '.'); i > 0 {
		host = host[:i]
	}
	if host == "" {
		host = "this-machine"
	}
	return Config{Machine: host, Sharing: ShareFull, RecentDays: DefaultRecentDays, ProjectColors: map[string]string{},
		Launch: LaunchTabs, RestoreMessage: DefaultRestoreMessage, TerminalWindow: "fleetdeck"}
}

// Load reads the config file. A missing file gives the defaults.
func Load() (Config, error) {
	c := Default()
	b, err := os.ReadFile(Path())
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, err
	}
	if c.ProjectColors == nil {
		c.ProjectColors = map[string]string{}
	}
	if c.Sharing != ShareStatus {
		c.Sharing = ShareFull
	}
	if c.RecentDays <= 0 || (!c.RecentDaysSet && c.RecentDays == 3) { // 3 was the old default
		c.RecentDays = DefaultRecentDays
	}
	if c.Launch != LaunchBackground {
		c.Launch = LaunchTabs
	}
	if c.RestoreMessage == "" {
		c.RestoreMessage = DefaultRestoreMessage
	}
	if c.TerminalWindow == "" {
		c.TerminalWindow = "fleetdeck"
	}
	return c, nil
}

// Save writes the config file atomically.
func (c Config) Save() error {
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return WriteFileAtomic(Path(), append(b, '\n'), 0o600)
}

// WriteFileAtomic writes to a temporary file next to path and renames it,
// so readers never see a half-written file.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Chmod(tmp.Name(), perm); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Location is where STATUS.md times are shown: TimeZone, or this machine's
// zone when it is empty or unknown.
func (c Config) Location() *time.Location {
	if c.TimeZone != "" {
		if loc, err := time.LoadLocation(c.TimeZone); err == nil {
			return loc
		}
	}
	return time.Local
}

// PinnedColors is Pinned as a set.
func (c Config) PinnedColors() map[string]bool {
	m := map[string]bool{}
	for _, p := range c.Pinned {
		m[p] = true
	}
	return m
}
