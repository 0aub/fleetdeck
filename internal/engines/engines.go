// Package engines discovers, reads and runs non-Claude coding sessions
// (OpenAI Codex CLI and Google Antigravity CLI) alongside Claude Code.
package engines

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/0aub/fleetdeck/internal/claude"
	"github.com/0aub/fleetdeck/internal/config"
)

// Supported session engines. Empty in saved JSON means EngineClaude.
const (
	EngineClaude = "claude"
	EngineCodex  = "codex"
	EngineAgy    = "agy"
)

// Sandbox levels for headless turn-based workers (codex and agy).
const (
	SandboxSafe     = "safe"      // workspace writes only, no network, no interactive prompts
	SandboxReadOnly = "read-only" // inspect and review only, no file edits
	SandboxOff      = "off"       // full host access without sandbox prompts
)

// Session pairs a parsed conversation with the engine that owns it.
type Session struct {
	claude.Session
	Engine string
}

// Normalize validates an engine name from user input.
func Normalize(s string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "claude", "claude-code":
		return EngineClaude, nil
	case "codex", "openai-codex":
		return EngineCodex, nil
	case "agy", "antigravity", "antigravity-cli":
		return EngineAgy, nil
	default:
		return "", fmt.Errorf("unknown engine %q (use claude, codex, or agy)", s)
	}
}

// Effective returns the canonical engine name, defaulting empty to claude.
func Effective(s string) string {
	if n, err := Normalize(s); err == nil {
		return n
	}
	return EngineClaude
}

// Label is the human-readable name for an engine.
func Label(s string) string {
	switch Effective(s) {
	case EngineCodex:
		return "Codex"
	case EngineAgy:
		return "Antigravity"
	default:
		return "Claude Code"
	}
}

// Badge is a short tag shown next to non-Claude sessions on the board,
// or "" for Claude Code so pure-Claude setups look unchanged.
func Badge(s string) string {
	switch Effective(s) {
	case EngineCodex:
		return "codex"
	case EngineAgy:
		return "agy"
	default:
		return ""
	}
}

// IsTurnBased reports whether fleetdeck drives managed sessions of this
// engine one headless turn per brief (with automatic reply forwarding).
func IsTurnBased(s string) bool {
	e := Effective(s)
	return e == EngineCodex || e == EngineAgy
}

// NormalizeSandbox validates a sandbox level from user input.
func NormalizeSandbox(s string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "safe", "workspace", "workspace-write":
		return SandboxSafe, nil
	case "read-only", "readonly", "ro", "plan":
		return SandboxReadOnly, nil
	case "off", "full", "none", "unsandboxed":
		return SandboxOff, nil
	default:
		return "", fmt.Errorf("unknown sandbox %q (use safe, read-only, or off)", s)
	}
}

// EffectiveSandbox returns the canonical sandbox mode, defaulting to safe.
func EffectiveSandbox(s string) string {
	if n, err := NormalizeSandbox(s); err == nil {
		return n
	}
	return SandboxSafe
}

// CodexBin finds the codex CLI executable.
func CodexBin(cfg config.Config) string {
	if cfg.CodexBin != "" {
		if st, err := os.Stat(cfg.CodexBin); err == nil && !st.IsDir() {
			return cfg.CodexBin
		}
	}
	if p, err := exec.LookPath("codex"); err == nil {
		return p
	}
	home, _ := os.UserHomeDir()
	for _, p := range []string{
		filepath.Join(home, ".local", "bin", "codex"),
		filepath.Join(home, ".npm-global", "bin", "codex"),
		filepath.Join(home, ".cargo", "bin", "codex"),
		"/opt/homebrew/bin/codex",
		"/usr/local/bin/codex",
		filepath.Join(home, ".local", "bin", "codex.exe"),
	} {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return "codex"
}

// AgyBin finds the Antigravity CLI (agy) executable.
func AgyBin(cfg config.Config) string {
	if cfg.AgyBin != "" {
		if st, err := os.Stat(cfg.AgyBin); err == nil && !st.IsDir() {
			return cfg.AgyBin
		}
	}
	if p, err := exec.LookPath("agy"); err == nil {
		return p
	}
	home, _ := os.UserHomeDir()
	for _, p := range []string{
		filepath.Join(home, ".local", "bin", "agy"),
		filepath.Join(home, ".gemini", "antigravity-cli", "bin", "agy"),
		"/opt/homebrew/bin/agy",
		"/usr/local/bin/agy",
		filepath.Join(home, ".local", "bin", "agy.exe"),
	} {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return "agy"
}

// Installed reports whether the engine's binary is available and returns its
// path and version string when present.
func Installed(cfg config.Config, engine string) (bin, version string, ok bool) {
	switch Effective(engine) {
	case EngineCodex:
		bin = CodexBin(cfg)
	case EngineAgy:
		bin = AgyBin(cfg)
	default:
		return "", "", false
	}
	p, err := exec.LookPath(bin)
	if err != nil {
		if st, serr := os.Stat(bin); serr != nil || st.IsDir() {
			return bin, "", false
		}
		p = bin
	}
	out, err := exec.Command(p, "--version").CombinedOutput()
	if err != nil && len(out) == 0 {
		out, _ = exec.Command(p, "version").CombinedOutput()
	}
	v := strings.TrimSpace(strings.Split(string(out), "\n")[0])
	return p, v, true
}
