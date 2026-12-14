package cli

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/fleet"
	"github.com/0aub/fleetdeck/internal/launch"
	"github.com/0aub/fleetdeck/internal/ui"
)

// DeskName is the managed session that answers for the whole fleet.
const DeskName = "fleetdeck"

// cmdDesk sets up the desk: a small managed session, with Remote Control
// and the fleet tools, that any Claude app able to message your Claude Code
// sessions (Claude Duet, the Claude app's Code tab) can ask about every
// session on every machine.
func cmdDesk(args []string) error {
	if len(args) > 0 && args[0] != "on" {
		return usagef("usage: fleetdeck desk   (turn it off with: fleetdeck stop %s, or fleetdeck rm %s)", DeskName, DeskName)
	}
	dir := deskDir()
	if err := writeDesk(dir, launch.Self()); err != nil {
		return fmt.Errorf("setting up the desk folder: %w", err)
	}
	fmt.Printf("  %s desk folder: %s\n", ui.Fg(ui.Green, "✓"), ui.Dim(dir))
	if err := trustFolder(dir); err != nil {
		fmt.Println(ui.Dim("    its first start may ask you to trust the folder: " + err.Error()))
	}

	reg, err := fleet.LoadRegistry()
	if err != nil {
		return err
	}
	m, ok := reg.ByName(DeskName)
	switch {
	case ok && m.Cwd != dir:
		return fmt.Errorf("a managed session is already called %q; rename it first (fleetdeck rm %s, then adopt it with --name)", DeskName, DeskName)
	case ok:
		m.Args = deskArgs(dir) // refresh after an update
	default:
		id, err := newSessionID()
		if err != nil {
			return err
		}
		if err := reg.Add(fleet.Managed{Name: DeskName, ID: id, Cwd: dir, Project: DeskName, Args: deskArgs(dir)}); err != nil {
			return err
		}
		fmt.Printf("  %s %s is a managed session\n", ui.Fg(ui.Green, "✓"), ui.Bold(DeskName))
	}
	if err := reg.Save(); err != nil {
		return err
	}
	if err := cmdStart([]string{DeskName}); err != nil {
		return err
	}
	fmt.Println()
	fmt.Println("  From Claude Duet or the Claude app, ask your Claude Code session " + ui.Bold(DeskName) + ":")
	fmt.Println(`  "Which sessions need me?" or "What did each project get done today?"`)
	fmt.Println(ui.Dim("  The first message may ask you to allow it. `up` and autostart keep the desk running."))
	return nil
}

func deskDir() string { return filepath.Join(config.Dir(), "desk") }

// writeDesk writes the desk's instructions and the files that give it the
// fleet tools. CLAUDE.md is fleetdeck's and is rewritten each time; your own
// lasting notes go in CLAUDE.local.md, which fleetdeck never touches. The
// tools are passed with --mcp-config rather than a project .mcp.json, which
// Claude Code would hold for approval in a tab nobody watches.
func writeDesk(dir, self string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte(deskInstructions), 0o644); err != nil {
		return err
	}
	mcp := map[string]any{"mcpServers": map[string]any{
		"fleetdeck": map[string]any{"command": self, "args": []string{"mcp"}},
	}}
	if err := writeJSON(filepath.Join(dir, "fleetdeck-mcp.json"), mcp); err != nil {
		return err
	}
	settings := map[string]any{"permissions": map[string]any{"allow": []string{"mcp__fleetdeck"}}}
	return writeJSON(filepath.Join(dir, "fleetdeck-settings.json"), settings)
}

// deskArgs are the claude flags that load the desk's tools and settings.
func deskArgs(dir string) []string {
	return []string{
		"--mcp-config", filepath.Join(dir, "fleetdeck-mcp.json"),
		"--settings", filepath.Join(dir, "fleetdeck-settings.json"),
	}
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

// trustFolder marks dir as trusted in Claude Code's settings so the desk's
// first start doesn't wait on the trust question in a tab nobody watches.
// Every other setting is kept; the file is replaced in one step.
func trustFolder(dir string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	path := filepath.Join(home, ".claude.json")
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("Claude Code hasn't been run here yet")
	}
	if err != nil {
		return err
	}
	var all map[string]any
	if err := json.Unmarshal(b, &all); err != nil {
		return errors.New("couldn't read ~/.claude.json")
	}
	projects, _ := all["projects"].(map[string]any)
	if projects == nil {
		projects = map[string]any{}
		all["projects"] = projects
	}
	p, _ := projects[dir].(map[string]any)
	if p == nil {
		p = map[string]any{}
		projects[dir] = p
	}
	if p["hasTrustDialogAccepted"] == true {
		return nil
	}
	p["hasTrustDialogAccepted"] = true
	out, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".fleetdeck-tmp"
	if err := os.WriteFile(tmp, out, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// newSessionID makes a random (version 4) UUID for a new conversation.
func newSessionID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

const deskInstructions = `# fleetdeck desk

You are the desk for this person's Claude Code sessions. Their messages reach
you from Claude Duet, the Claude app or a terminal, often from a phone. You
answer questions about their sessions and pass work between them, with the
fleetdeck tools: fleet_board, fleet_session, fleet_requests, fleet_send,
fleet_nudge, fleet_restart and fleet_stop. They reach every session on every
machine that shares this person's hub.

## How to answer

- Start from live data every time: call fleet_board, then fleet_session for
  the sessions the question is about. Never answer from an earlier call.
- Lead with what needs the person: sessions waiting on them, then problems
  (errors, a session stuck or closed by surprise, a disconnected machine),
  then progress.
- For a progress report, read each active session's latest reply and give,
  per project: done, in progress, blocked, next. Name the session for each.
- Keep it short: one line per session, plain words, no tables.
- If a question is unclear, for example which session, ask one short question.

## How to act

- Pass "from": "fleetdeck desk" on every tool call that acts.
- To message a session, use fleet_send with its name and the person's words.
  Say whether it arrived, and give its reply when it comes.
- Use fleet_nudge when a session should read its messages and carry on.
- Use fleet_restart or fleet_stop only when the person names that session
  and asks for it.
- Don't edit files, run builds or change code here: this folder holds only
  your instructions. Send project work to the session that owns the project.

Your own lasting notes for the desk go in CLAUDE.local.md next to this file.
fleetdeck rewrites this file when you run ` + "`fleetdeck desk`" + ` again.
`
