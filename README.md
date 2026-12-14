# fleetdeck

**Let any Claude chat see and steer your Claude Code sessions, on every machine you own.**

<p align="center"><img src="docs/images/home.png" width="720" alt="fleetdeck home screen"></p>

Claude Code sessions run on your machines. Claude chats (Claude Duet,
claude.ai, the desktop app) run in the cloud and can't reach them. fleetdeck
connects the two through a private GitHub repo that you own, called the hub.

- **See** every session on every machine: its project, state and latest reply
- **Steer** them from any Claude chat: send a message, nudge, restart, stop
- **Scope** each chat to some sessions or all of them
- **Keep them alive**: they reopen after a crash or a reboot, with their names and Remote Control on

Nothing is sent to the fleetdeck author. Your sessions' data goes only to your
own private hub, and each machine chooses whether it shares replies or only
states.

## The board

Every session, grouped by project, each project with its own color. Sessions
that are waiting for you come first.

<p align="center"><img src="docs/images/status.png" width="720" alt="fleetdeck status"></p>

`fleetdeck` keeps it on screen, live (`fleetdeck watch` opens the same screen).
`fleetdeck dashboard` opens the same board in your browser, with buttons to
message, nudge, restart or stop a session:

<p align="center"><img src="docs/images/dashboard.png" width="820" alt="fleetdeck dashboard"></p>

States:

| State   | Meaning |
|---------|---------|
| working | active in the last 2 minutes |
| waiting | its last reply asks you something, or a tool call waits for approval |
| idle    | running, quiet, not asking anything |
| stopped | no process |
| offline | its machine hasn't reported in for 15 minutes |

## Install

Linux, macOS and WSL:

```sh
curl -fsSL https://raw.githubusercontent.com/0aub/fleetdeck/main/install.sh | sh
```

Windows (PowerShell):

```powershell
irm https://raw.githubusercontent.com/0aub/fleetdeck/main/install.ps1 | iex
```

Both download one program, check its SHA-256 against the release, and put it
in your user folder. You need `git`. To create the hub for you, the
[GitHub CLI](https://cli.github.com) (`gh`) helps but isn't required.

## Set up

```sh
fleetdeck init
```

Five questions: this machine's name, what it shares, the hub repo, which
sessions to manage, and whether to connect the Claude desktop app.

On your other machines, install and run `fleetdeck init` with the same hub.

## Connect a Claude chat

There are two ways, depending on what the chat can do.

**The Claude desktop app or Claude Code (recommended):**

```sh
fleetdeck connect desktop        # the Claude desktop app
fleetdeck connect claude-code    # Claude Code
```

fleetdeck adds itself to the app's settings (keeping a backup) as a tool
server. Restart the app, and every chat gets the tools `fleet_board`,
`fleet_session`, `fleet_send`, `fleet_nudge`, `fleet_restart`, `fleet_stop`
and `fleet_requests`. Ask a chat "what are my Claude Code sessions doing?"

Sessions on this machine are reached right away; sessions on other machines
through the hub, within a minute. To limit what the chats can reach, add a
controller with a scope and connect as it:
`fleetdeck connect desktop --as NAME`. `fleetdeck mcp config` prints the
settings for doing it by hand.

**A chat that can write to GitHub: through the hub.** `fleetdeck controller
add` prints a message to paste into the chat. The chat reads the board from
the hub and asks for actions by adding small files to it. This needs a GitHub
tool that can create files. Claude's built-in GitHub connector is read-only:
with it, a chat can read the board but can't steer sessions.

## Using it

Run `fleetdeck` on its own to open the interactive screen: move with the
arrow keys, Enter opens a session's whole latest reply, and single keys act
on the selected session (`m` message, `n` nudge, `r` restart, `s` stop or
start). The activity panel shows every request as it happens, and who sent it.

```sh
fleetdeck                           # the interactive screen
fleetdeck status                    # the board
fleetdeck watch                     # the same screen as fleetdeck alone
fleetdeck dashboard                 # the board in your browser
fleetdeck adopt SESSION --name api  # manage a session under a permanent name
fleetdeck send api "run the tests"  # message a session on any machine
fleetdeck nudge api                 # tell it to read its messages and carry on
fleetdeck up                        # open every managed session (after a crash)
fleetdeck stop api                  # stop and pause it; up skips paused ones
fleetdeck help                      # everything else
```

### Managed sessions

fleetdeck sees every Claude Code session from the last few days. Adopting one
gives it a permanent name and lets fleetdeck reopen it. Each opens in a tab of
one terminal window (Windows Terminal, macOS Terminal, or tmux on Linux),
colored by project, with Remote Control on under the same name.

A session belongs to the git repo it was started in. For a session started in
a folder above several repos, put a `.fleetdeck` file in that folder:

```
project: my-app
```

### Controllers

A controller is a named Claude chat allowed to steer sessions. Each has a scope:

```sh
fleetdeck controller add duet "*"                  # everything
fleetdeck controller add architect "my-app-*"       # sessions by name
fleetdeck controller add reviewer "project:my-app" "!research"
fleetdeck controller list
fleetdeck controller rm reviewer
```

Through `fleetdeck mcp --as NAME`, or through the hub: a controller reads
`board.md` on the hub's `board` branch, and asks for an action by adding a
small file under `requests/` on `main`. The machine that runs the session
checks the scope, carries it out within a minute, and files the result under
`done/`. Full instructions for the chat are in the hub's `CONTROLLER.md`,
written by fleetdeck.

A message always reaches the session marked as coming from the controller,
never as your approval.

### Keeping it running

```sh
fleetdeck autostart on   # reopen sessions and start the daemon at sign-in
fleetdeck daemon         # is the daemon running?
```

The daemon syncs with the hub every minute: it publishes this machine's
sessions, carries out requests, and rebuilds the board. A session that crashes
restarts in its tab, up to 3 times an hour.

### Sharing

```sh
fleetdeck config sharing status   # this machine shares names and states only
fleetdeck config sharing full     # titles and latest replies too (default)
```

Use `status` on a machine whose work shouldn't leave it, such as a work
computer. Folder paths are never shared.

## How it works

```
 your machines                         GitHub (private)              Claude chats
 ┌──────────────────┐   every minute   ┌────────────────────┐  reads  ┌──────────────┐
 │ fleetdeck daemon │ ───────────────▶ │ hub repo           │ ◀────── │ Duet,        │
 │ Claude Code      │   status, board  │  board   (status)  │         │ claude.ai,   │
 │ sessions         │ ◀─────────────── │  main    (requests)│ ──────▶ │ desktop app  │
 └──────────────────┘     requests     └────────────────────┘  writes └──────────────┘
```

- Each machine force-pushes its own `status/<machine>` branch, so machines never conflict and old status doesn't pile up.
- The `board` branch holds `board.md`, made for a chat to read in one file.
- Requests are plain files on `main`, so you can read every request a chat made, and when.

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
