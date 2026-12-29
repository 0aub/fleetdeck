// Package launch starts and stops managed Claude Code sessions.
//
// Sessions open either in a terminal tab (the default, with Remote Control
// on and the session's name) or as Claude Code background sessions. Inside a
// tab, fleetdeck runs `fleetdeck run-session NAME`, which starts claude with
// the right flags and keeps the tab open if claude crashes.
package launch

import (
	"errors"
	"fmt"
	"github.com/0aub/fleetdeck/internal/note"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/0aub/fleetdeck/internal/claude"
	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/engines"
)

// Session is what the launcher needs to know about a managed session.
type Session struct {
	Name  string
	ID    string
	Cwd   string
	Color string // tab color, "#RRGGBB"
	// Parent is the lead this session works under; empty for a lead.
	Parent string
	// Engine is "claude" (default when empty), "codex", or "agy".
	Engine string
	// Sandbox sets the permission level for headless workers.
	Sandbox string
}

// ErrRunning means the session already has a live process.
var ErrRunning = errors.New("already running")

// Running reports whether a Claude Code session has a live process.
func Running(id string) bool {
	_, ok := claude.FindRunning(config.ClaudeDir()).ByID[id]
	return ok
}

// RunningSession reports whether session s currently has a live process.
func RunningSession(s Session) bool {
	if engines.IsTurnBased(s.Engine) {
		if engines.ActiveTurnPID(s.Name) > 0 {
			return true
		}
		_, ok := engines.FindRunning(s.Engine).ByID[s.ID]
		return ok
	}
	return Running(s.ID)
}

// Start opens the session. prompt, when not empty, is sent as its first
// message (for example the restore message after a crash).
func Start(cfg config.Config, s Session, prompt string) error {
	if engines.IsTurnBased(s.Engine) {
		if err := engines.CheckBinary(cfg, s.Engine); err != nil {
			return err
		}
		clearClosing(s.ID)
		note.EnsureInitial(s.Cwd, s.Name, "ready for first brief")
		if p := strings.TrimSpace(prompt); p != "" {
			return engines.EnqueueTurn(Self(), s.Name, engines.TurnItem{
				From:     "fleetdeck@" + cfg.Machine,
				Text:     p,
				Wrapped:  p,
				ReportTo: s.Parent,
				At:       time.Now().UTC(),
			})
		}
		if engines.HasPendingInbox(s.Name) {
			return engines.EnsureTurnWorker(Self(), s.Name)
		}
		return nil
	}
	if Running(s.ID) {
		return ErrRunning
	}
	if err := CheckClaude(cfg); err != nil {
		return fmt.Errorf("%w. Then run `fleetdeck start %s`", err, s.Name)
	}
	clearClosing(s.ID)
	if cfg.Launch == config.LaunchBackground {
		return startBackground(cfg, s, prompt)
	}
	if prompt != "" {
		if err := writePrompt(s.ID, prompt); err != nil {
			return err
		}
	}
	return openTab(cfg, s)
}

// Stop ends the session's process. It leaves a marker first, so its tab
// closes quietly and the daemon knows the stop was on purpose.
func Stop(cfg config.Config, s Session) error {
	markClosing(s.ID)
	if engines.IsTurnBased(s.Engine) {
		return engines.StopTurn(s.Name)
	}
	if cfg.Launch == config.LaunchBackground {
		if out, err := exec.Command(ClaudeBin(cfg), "stop", s.ID).CombinedOutput(); err == nil {
			return nil
		} else if !Running(s.ID) {
			return nil
		} else {
			return fmt.Errorf("claude stop: %s", string(out))
		}
	}
	pid, ok := claude.FindRunning(config.ClaudeDir()).ByID[s.ID]
	if !ok {
		return nil // not running
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return terminate(p)
}

// Restart stops the session, waits for it to end, and starts it again with
// prompt.
func Restart(cfg config.Config, s Session, prompt string) error {
	if err := Stop(cfg, s); err != nil {
		return err
	}
	if engines.IsTurnBased(s.Engine) {
		return Start(cfg, s, prompt)
	}
	for i := 0; i < 30 && Running(s.ID); i++ {
		time.Sleep(time.Second)
	}
	if Running(s.ID) {
		return errors.New("the old process did not exit within 30 seconds")
	}
	return Start(cfg, s, prompt)
}

// ClaudeBin is the claude program to run: the saved one while it still
// exists, otherwise wherever claude is now (it moves when you reinstall it,
// for example from npm to the standalone installer).
func ClaudeBin(cfg config.Config) string {
	if cfg.ClaudeBin != "" {
		if st, err := os.Stat(cfg.ClaudeBin); err == nil && !st.IsDir() {
			return cfg.ClaudeBin
		}
	}
	if p, err := exec.LookPath("claude"); err == nil {
		return p
	}
	// started without your login shell (autostart, the daemon, an MCP
	// client), PATH may miss where claude is installed
	home, _ := os.UserHomeDir()
	for _, p := range []string{
		filepath.Join(home, ".local", "bin", "claude"),
		filepath.Join(home, ".claude", "local", "claude"),
		filepath.Join(home, ".npm-global", "bin", "claude"),
		"/opt/homebrew/bin/claude",
		"/usr/local/bin/claude",
		filepath.Join(home, ".local", "bin", "claude.exe"),
	} {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return "claude"
}

// SessionArgs are the claude flags for a managed session: resume its
// conversation (or start it under its id if it has none yet), give it its
// name, turn Remote Control on, then the user's extra flags.
func SessionArgs(cfg config.Config, s Session, prompt string) []string {
	var args []string
	if transcriptExists(s.ID) {
		args = append(args, "--resume", s.ID)
	} else {
		args = append(args, "--session-id", s.ID)
	}
	args = append(args, "--name", s.Name, "--remote-control", s.Name)
	args = append(args, noteArgs(s)...)
	args = append(args, cfg.ClaudeArgs...)
	if prompt != "" {
		args = append(args, prompt)
	}
	return args
}

// noteArgs tell the session to keep its status note (see package note).
func noteArgs(s Session) []string {
	if s.Cwd == "" {
		return nil
	}
	return []string{"--append-system-prompt",
		note.Instructions(note.Path(s.Cwd, s.Name), s.Name) + " " + note.RoleInstructions(s.Name, s.Parent)}
}

func startBackground(cfg config.Config, s Session, prompt string) error {
	if !transcriptExists(s.ID) {
		return errors.New("background mode can only resume an existing conversation; open it once in a tab first")
	}
	if prompt == "" {
		prompt = cfg.RestoreMessage
	}
	note.Prepare(s.Cwd)
	args := append([]string{"--resume", s.ID, "--bg", "--name", s.Name}, noteArgs(s)...)
	args = append(args, cfg.ClaudeArgs...)
	args = append(args, prompt)
	cmd := exec.Command(ClaudeBin(cfg), args...)
	cmd.Dir = existingDir(s.Cwd)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("claude --bg: %s", string(out))
	}
	return nil
}

func transcriptExists(id string) bool {
	m, _ := filepath.Glob(filepath.Join(config.ClaudeDir(), "projects", "*", id+".jsonl"))
	return len(m) > 0
}

func existingDir(d string) string {
	if st, err := os.Stat(d); err == nil && st.IsDir() {
		return d
	}
	home, _ := os.UserHomeDir()
	return home
}

// --- prompts and closing markers, kept in fleetdeck's folder ---

func promptPath(id string) string  { return filepath.Join(config.Dir(), "prompts", id+".txt") }
func closingPath(id string) string { return filepath.Join(config.Dir(), "closing", id) }

func writePrompt(id, text string) error {
	if err := os.MkdirAll(filepath.Dir(promptPath(id)), 0o700); err != nil {
		return err
	}
	return os.WriteFile(promptPath(id), []byte(text), 0o600)
}

// TakePrompt returns and removes the first message waiting for a session.
func TakePrompt(id string) string {
	b, err := os.ReadFile(promptPath(id))
	if err != nil {
		return ""
	}
	os.Remove(promptPath(id))
	return string(b)
}

func markClosing(id string) {
	os.MkdirAll(filepath.Dir(closingPath(id)), 0o700)
	os.WriteFile(closingPath(id), []byte(time.Now().UTC().Format(time.RFC3339)), 0o600)
}

func clearClosing(id string) { os.Remove(closingPath(id)) }

// TakeClosing reports whether the session was stopped on purpose, and
// clears the marker.
func TakeClosing(id string) bool {
	if _, err := os.Stat(closingPath(id)); err != nil {
		return false
	}
	os.Remove(closingPath(id))
	return true
}

// WasStoppedOnPurpose reports whether a stop marker exists, without
// clearing it.
func WasStoppedOnPurpose(id string) bool {
	_, err := os.Stat(closingPath(id))
	return err == nil
}
