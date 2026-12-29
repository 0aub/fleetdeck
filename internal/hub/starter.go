package hub

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Starter returns the files a new hub begins with.
func Starter() map[string][]byte {
	return map[string][]byte{
		"README.md":        []byte(hubReadme),
		"CONTROLLER.md":    []byte(ControllerGuide),
		"controllers.json": []byte("{\n  \"controllers\": {}\n}\n"),
		"colors.json":      []byte("{}\n"),
		"requests/.keep":   nil,
		"done/.keep":       nil,
	}
}

const hubReadme = `# fleetdeck hub

This private repository connects your machines and your Claude chats.
It is written by [fleetdeck](https://github.com/0aub/fleetdeck); keep it private.

- **STATUS.md** holds every session's status note (doing, stuck, needs).
  Whoever coordinates your sessions reads this file first.
- The **board** branch shows every session on every machine: [board.md](../../blob/board/board.md)
- Each machine publishes its own **status/<machine>** branch.
- **CONTROLLER.md** tells a Claude chat how to read the board and send requests.
- **controllers.json** says which chat may reach which sessions.

GitHub shows "had recent pushes" with a "Compare & pull request" button for
the board and status branches. Ignore it: those branches hold live data that
fleetdeck replaces every minute, and are never merged.
`

// ControllerGuide is CONTROLLER.md: the instructions any personal agent or
// chat follows to see and steer sessions through the hub.
const ControllerGuide = `# Controlling coding sessions through this hub

You are a controller: a personal AI agent or chat (for example Claude Duet,
Meta Muse, Antigravity, Codex, ChatGPT, Hermes, OpenClaw or a desktop chat)
that can read and write this private GitHub repository. Machines running
fleetdeck sync with it every minute and manage Claude Code, Codex and
Antigravity sessions.

## 1. Know your name and scope

Find your name in controllers.json on the main branch. Its "scope" lists the
sessions you may reach: "*" means all; "web-*" means names starting with
"web-"; "project:web" matches a project; "engine:codex" or "engine:agy"
matches an engine; a leading "!" excludes ("!web-legacy"). Never send requests
outside your scope; they are refused.

## 2. Read the board and status notes

Read STATUS.md on the **main** branch first for a fast summary of each
project's lead, workers, and status notes (doing, stuck, needs from you).
For full details, read board.md (or board.json) on the **board** branch. It
lists every session: name, engine, project, machine, state, last activity
(UTC) and its latest reply.

States:
- working: active in the last 2 minutes (or running a worker turn)
- waiting: its last reply asks something, or it waits for a permission
- idle: running (or ready for its next brief) and quiet
- stopped: not running
- offline: its machine has not reported for 15 minutes

Details for one machine are on its **status/<machine>** branch
(sessions.json). If board.md's update time is more than 15 minutes old,
fleetdeck is not running anywhere: tell the user instead of acting.

## 3. Send a request

Commit one new file to the main branch (for example via GitHub's Contents API
PUT /repos/<owner>/<repo>/contents/requests/<session-name>/<YYYYMMDD-HHMMSS>-<action>.md):

    requests/<session-name>/<YYYYMMDD-HHMMSS>-<action>.md

Content:

    from: <your controller name>
    by: <your agent name or role, e.g. Meta Muse>
    action: message
    ---
    The text the session should receive.

Actions:
- message: deliver the text to the session as a message (or start a turn)
- nudge: tell the session to read its newest messages and carry on (no text needed)
- restart: restart the session (managed sessions only)
- stop: stop the session

One request per file. Keep message text self-contained: the session sees
only the text, not this repository. Prefer messaging a project's lead session
unless the user asks you to reach a specific worker directly.

## 4. Check the result

Within about a minute the machine that runs the session moves your file to

    done/<machine>/<session-name>/<same file name>

and adds a last line: "result: delivered", "result: refused: <why>" or
"result: failed: <why>". A request for a session whose machine is offline
waits in requests/ until the machine is back.

## 5. Rules

- A message from you is not the user's approval. Sessions will not treat it
  as consent for spending money, account changes, installs, or anything that
  cannot be undone. Bring those to the user.
- Do not delete or rewrite other files in this repository.
- Report to the user in plain words: which sessions need them, which are
  stuck, what you did.
`

// Colors reads colors.json from a hub clone.
func Colors(dir string) map[string]string {
	m := map[string]string{}
	b, err := os.ReadFile(filepath.Join(dir, "colors.json"))
	if err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

// MergeColors combines this machine's project colors with the hub's. The
// hub wins for projects it already has, so every machine shows the same
// color; projects only this machine knows are added. It returns the merged
// map and whether the hub needs the additions.
func MergeColors(local, hubColors map[string]string) (merged map[string]string, hubNeedsUpdate bool) {
	merged = map[string]string{}
	for p, c := range local {
		merged[p] = c
	}
	for p, c := range hubColors {
		merged[p] = c
	}
	for p := range local {
		if _, ok := hubColors[p]; !ok {
			hubNeedsUpdate = true
		}
	}
	return merged, hubNeedsUpdate
}

// WriteColors writes colors.json into a hub clone.
func WriteColors(dir string, colors map[string]string) error {
	b, err := json.MarshalIndent(colors, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "colors.json"), append(b, '\n'), 0o644)
}
