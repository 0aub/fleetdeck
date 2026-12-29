# fleetdeck

**One map of every Claude Code, Codex, and Antigravity session on every
machine you own: what each one is doing, what blocks it, and what it needs
from you.**

<p align="center"><img src="docs/images/app.png" width="860" alt="the fleetdeck map: projects with their lead sessions and children, each with its state and its own note"></p>

- **The map.** Every project with its lead session and the children under
  it. Each row shows the session's own note: what it needs from you first,
  then what blocks it, then what it is doing.
- **Status notes.** Each session keeps three short lines about itself, and
  fleetdeck gathers them into one `STATUS.md` that any Claude chat can read.
- **Leads and children.** A lead briefs its children and decides small
  things; children report to their lead. You hear only what needs you.
- **Sessions that stay alive.** Fixed names, Remote Control always on,
  reopened after a crash or a reboot.
- **Every machine, one view.** Machines meet in a private GitHub repo that
  you own. Nothing goes to the fleetdeck author.

New to Claude Code or Claude Duet? Start with the
**[getting started guide](docs/guide.md)**: a lead with workers, steering
them from any chat, and what the status notes give you.

## Install

Linux, macOS and WSL:

```sh
curl -fsSL https://raw.githubusercontent.com/0aub/fleetdeck/main/install.sh | sh
```

Windows (PowerShell):

```powershell
irm https://raw.githubusercontent.com/0aub/fleetdeck/main/install.ps1 | iex
```

You need `git` and a current Claude Code (`claude update`). If Claude Code
was installed with npm and won't update, install the standalone version:
`curl -fsSL https://claude.ai/install.sh | bash`. The
[GitHub CLI](https://cli.github.com) helps create the hub but isn't required.
`fleetdeck doctor` checks all of this.

## Set up

On your first machine:

```sh
fleetdeck init
```

Five short steps: this machine's name, what it shares, your hub (a private
GitHub repo that joins your machines; choose "make a new hub"), which
sessions to manage, and connecting Claude (the desktop app, and Claude Code
so leads and workers can message each other). At the end it prints the command
for your other machines:

```sh
fleetdeck init --join your-github-name/fleet-hub
```

If GitHub isn't signed in on a machine, `init` says so and opens the GitHub
sign-in for you.

## Leads and children

**A new project.** Make its lead, then workers under it (Claude Code,
OpenAI Codex, or Google Antigravity):

```sh
fleetdeck new app-lead ~/code/my-app
fleetdeck new web-review ~/code/my-app --under app-lead
fleetdeck new api-codex ~/code/my-app --engine codex --under app-lead
fleetdeck new ui-agy ~/code/my-app --engine agy --under app-lead
```

Codex (`--engine codex`) and Antigravity (`--engine agy`) workers run
headless turns in the background with no extra terminal windows, keep the
same conversation ID across briefs and restarts, maintain their status
notes, and **forward their replies back to their lead automatically**. Use
`--sandbox safe` (the default: workspace edits only, no network),
`--sandbox read-only` (for code review workers), or `--sandbox off`.

**Sessions you already have.** Manage them with `a` in the app, then put
each one under its lead:

```sh
fleetdeck parent api-worker app-lead
```

Each session starts with a fixed name, Remote Control, its status note and
its role. A child takes its briefs from its lead and reports there first; a
lead keeps the project's design consistent, decides small things and
records them, and brings you only what needs you: spending, steps that
can't be undone, legal or security risk, and changes to what users see.
Leads and children can run on different machines.

To rename a session, press `e` on it in the app, or:

```sh
fleetdeck rename api-worker api-review
```

Its conversation, lead and children stay the same. A running session shows
the new name in Claude after its next restart (`r`).

## The app

```sh
fleetdeck
```

| Key | Does |
|---|---|
| `Tab` | next page: map, all sessions, activity |
| `↑` `↓` | move between sessions |
| `Enter` | open a session: its whole latest reply |
| `m` | message the session |
| `n` | nudge: read your messages and carry on |
| `r` / `s` | restart / stop (or start a stopped one) |
| `e` | rename a managed session, on any machine |
| `a` | manage a session: fixed name, reopened after a crash |
| `x` / `h` | archive a closed session / show archived ones |
| `q` | quit |

## Status notes

Every session fleetdeck starts keeps a note with three lines:

```
doing: what it is doing now
stuck: what blocks it, or nothing
needs: what it needs from you, or nothing
```

The note lives in `.fleetdeck/notes/` in the session's folder and never
reaches your repo's history. fleetdeck gathers every note from every machine
into `STATUS.md` on your hub, grouped by project, lead first, with each
session's state and how long it has waited on you. A note that its session
kept working past for two hours is marked stale. STATUS.md changes only when
a note does, at most every five minutes, and holds no file contents.

## From Claude

**Claude Duet and the Code tab of the Claude app** list and message your
sessions directly, because each one runs Remote Control under its name.
Allow Duet access to your Claude Code sessions once, then ask: "Which of my
sessions need me?"

**A chat or CLI with the fleet tools:**

```sh
fleetdeck connect desktop        # the Claude desktop app
fleetdeck connect claude-code    # Claude Code
fleetdeck connect agy            # Google Antigravity CLI
fleetdeck connect codex          # OpenAI Codex CLI
```

Restart the app, and its chats can read the map and message, nudge or
restart any session. To use them from your phone in Claude, open the chat in
the desktop app once, choose **+ > Add folder**, and pick the
`fleetdeck-link` folder that `connect desktop` made.

## From Meta Muse or any personal agent

Any personal AI agent (Meta Muse, Hermes, OpenClaw, ChatGPT Actions, or
mobile shortcuts) can see and steer your sessions in two ways, without
affecting Claude Duet:

1. **Zero-server Cloud Mode (through your private GitHub hub, no open ports):**
   ```sh
   fleetdeck controller add muse "*-lead"   # or "*" for all sessions
   fleetdeck controller prompt muse
   fleetdeck serve --openapi-github --as muse > fleetdeck-github-openapi.json
   ```
   Give Meta Muse a fine-grained GitHub token scoped only to your private hub
   repo (`Contents: Read & Write`) and import `fleetdeck-github-openapi.json`
   as a Custom Connector (or use its GitHub connector with the prompt).

2. **Live Real-Time Gateway (REST + OpenAPI 3.1 + Streamable HTTP MCP):**
   ```sh
   fleetdeck serve --as muse
   ```
   Serves `/api/v1/*`, `/openapi.json` (ready for Meta Muse Custom Connectors
   over Tailscale Funnel or Cloudflare Tunnel), and `POST /mcp` (Streamable
   HTTP MCP), protected by a 256-bit Bearer token in
   `~/.config/fleetdeck/api-token`.

## Commands

```
Setup      init · connect · serve · hub · autostart
Sessions   status · new · adopt · parent · rename · rm · up · start · stop · restart · send · nudge
Upkeep     doctor · update · config · controller · daemon · version · help
```

`fleetdeck help COMMAND` explains each one. The everyday ones:

```sh
fleetdeck up                        # reopen every managed session
fleetdeck send api "run the tests"  # message a session on any machine
fleetdeck doctor                    # check everything
fleetdeck update                    # install the latest version
```

## Privacy

```sh
fleetdeck config sharing status   # share names, states and notes only
```

Use it on a machine whose work shouldn't leave it: replies stay on the
machine, and folder paths are never shared. Keep the hub repo private.

## How it works

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/how-it-works-dark.svg">
  <img src="docs/images/how-it-works-light.svg" width="100%" alt="Claude apps reach fleetdeck on this machine; machines exchange status through the hub every minute">
</picture>

- **On each machine,** fleetdeck reads its Claude Code sessions, keeps the
  managed ones running, and syncs with the hub every minute.
- **The hub** is a private GitHub repo you own. Each machine publishes its
  sessions and notes there, and `STATUS.md` sums them up.
- **Claude apps** reach sessions through Remote Control or the fleet tools.

## Build from source

Go 1.22 or newer, no other dependencies:

```sh
git clone https://github.com/0aub/fleetdeck
cd fleetdeck
make build    # ./dist/fleetdeck
make check    # format, vet, tests
```

## License

MIT
