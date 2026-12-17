# fleetdeck

**See and steer your Claude Code sessions, on every machine you own, from
your terminal or from any Claude chat.**

<p align="center"><img src="docs/images/app.png" width="860" alt="the fleetdeck app"></p>

- **One screen** for every session on every machine: its project, its state
  (working, waiting for you, idle, closed, or disconnected when its machine stops reporting) and its latest reply.
- **Steer** from the screen or from a Claude chat: message, nudge, restart,
  stop. Every request shows who sent it.
- **Keep sessions alive:** they reopen after a crash or a reboot, with their
  names and Remote Control on.

Nothing goes to the fleetdeck author. Machines meet in a private GitHub repo
that you own (the hub), and each machine chooses whether it shares replies or
only states.

## Install

Linux, macOS and WSL:

```sh
curl -fsSL https://raw.githubusercontent.com/0aub/fleetdeck/main/install.sh | sh
```

Windows (PowerShell):

```powershell
irm https://raw.githubusercontent.com/0aub/fleetdeck/main/install.ps1 | iex
```

One program, checked against the release's SHA-256. You need `git`. The
[GitHub CLI](https://cli.github.com) (`gh`) helps create the hub but isn't required.

## Set up

```sh
fleetdeck init
```

Five steps: this machine's name, what it shares, the hub, which sessions to
manage, and connecting the Claude desktop app. On your other machines, run
`fleetdeck init` with the same hub and they join the same screen.

## The app

```sh
fleetdeck
```

| Key | Does |
|---|---|
| `↑` `↓` | move between sessions |
| `Enter` | open a session: its whole latest reply (`Esc` back) |
| `Tab` | next page: map, then all sessions, then activity (every request in full) |
| `m` | type a message to the session |
| `n` | nudge: tell it to read its messages and carry on |
| `r` / `s` | restart / stop (or start a stopped one) |
| `a` | manage a session: a fixed name, reopened after a crash |
| `x` | archive a closed session (`h` shows archived ones) |
| `q` | quit |

The app opens on the **map**: each project with its lead and the children
under it, on every machine. Each row shows the session's own note: what it
needs from you (in yellow), else what blocks it, else what it is doing.
Running sessions that aren't on the map are listed under them. The
sessions page puts sessions waiting for you first. Each project has its own
color.

## From a Claude chat

```sh
fleetdeck connect desktop        # the Claude desktop app
fleetdeck connect claude-code    # Claude Code
```

fleetdeck adds itself to the app's settings (keeping a backup). Restart the
app, and its chats can read the board and message your sessions. Ask one:
"What are my Claude Code sessions doing?"

Chats give their role when they act ("lead architect"), so every request
shows who sent it. To limit what chats can reach, make a controller with a
scope and connect as it:

```sh
fleetdeck controller add reviewer "web-*"
fleetdeck connect desktop --as reviewer
```

### Status notes

Every session fleetdeck starts keeps a short status note, so whoever
coordinates your sessions (you, Claude Duet, any Claude chat with access to
your hub) reads one file instead of transcripts. The note has three lines:

```
doing: what the session is doing now
stuck: what blocks it, or nothing
needs: what it needs from you, or nothing
```

- fleetdeck tells each session it starts to keep its note, through Claude
  Code's `--append-system-prompt`. Nothing is added to your repos: notes
  live in `.fleetdeck/notes/` in the session's folder, which fleetdeck adds
  to the repo's local `.git/info/exclude`.
- The daemon collects the notes from every machine into **`STATUS.md` on
  your hub's main branch**: one section per project, each lead followed by
  its children. Each session shows its role, repo, state (with "waiting
  since" when it waits on you), when its note was last updated, and the
  three lines. A session that kept working more than 2 hours past its last
  note gets `stale: yes` instead of passing old lines off as current.
- Each project has a **lead** session and its **children**. Make them with
  `fleetdeck new NAME FOLDER` (a lead) or
  `fleetdeck new NAME FOLDER --under LEAD` (a child). Move an existing one
  with `fleetdeck parent NAME LEAD`, or `none` to make it a lead. A child is
  listed in its lead's project, wherever its folder is.
- fleetdeck tells each session its role when it starts: a child takes its
  briefs from its lead and reports there first with `fleet_send`; a lead
  briefs its children, keeps the design consistent, decides small things
  and records them, and brings you only what needs you. Sessions need the
  fleet tools for this: `fleetdeck connect claude-code`, once.
- STATUS.md is committed only when a note changes or a session starts or
  stops waiting on you, and at most once every 5 minutes. It holds the three lines and at most the first sentence (100
  characters) of a session's last reply; nothing at all of the reply when
  `config sharing status` is set. Keep the hub private.
- Times are in the machine's time zone, or `fleetdeck config time-zone
  Europe/London`.

Sessions that were already running pick up the note instructions the next
time fleetdeck starts them: `fleetdeck restart NAME`.

### From your phone

**Claude Duet, or the Code tab of the Claude app:** nothing to set up.
fleetdeck starts every managed session with Remote Control under its name,
so these apps list your sessions on every machine and message them by name.
In Duet, allow access to your Claude Code sessions once (Duet's settings,
"Change Claude's access"), then ask: "Which of my Claude Code sessions need
me?" The first message to each session may ask you to allow it.

**A Claude chat with the fleet tools:** link the chat to one machine that is
on most of the time. Through the hub it reaches every machine.

1. Install the Claude desktop app and sign in with the account the chat is in.
2. Run `fleetdeck connect desktop`. It asks where to make the link folder
   (your home folder by default, as `fleetdeck-link`) and makes it.
3. Quit the desktop app fully and open it again.
4. Open the chat in the desktop app, choose **+ > Add folder**, and pick the
   link folder.
5. Ask the chat: "Show my fleetdeck board."

Already connected? `fleetdeck connect link` makes only the folder. The chat
works from your phone while that machine and the desktop app are on.

## Commands

Everything the app does also works as a command, for scripts and other
sessions:

```
Setup      init · connect · hub · autostart
Sessions   status · new · adopt · parent · rm · up · start · stop · restart · send · nudge
Upkeep     doctor · update · config · controller · daemon · version · help
```

`fleetdeck help COMMAND` explains each one. The ones you'll use most:

```sh
fleetdeck up                        # after a crash: reopen every managed session
fleetdeck send api "run the tests"  # message a session on any machine
fleetdeck doctor                    # check everything, and why a session doesn't show
fleetdeck update                    # install the latest version
```

### Managed sessions

Managed sessions have a fixed name and reopen after a crash, each in a tab of
one terminal window (Windows Terminal, macOS Terminal, or tmux), colored by
project, with Remote Control on. `fleetdeck stop` pauses one so `up` leaves it
alone. `fleetdeck autostart on` reopens them when you sign in.

A session belongs to the git repo it was started in. For one started above
several repos, put a `.fleetdeck` file in that folder:

```
project: my-app
```

### Sharing

```sh
fleetdeck config sharing status   # this machine shares names and states only
```

Use it on a computer whose work shouldn't leave it. Folder paths are never shared.

## How it works

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/how-it-works-dark.svg">
  <img src="docs/images/how-it-works-light.svg" width="100%" alt="Claude apps reach fleetdeck on this machine through the fleet tools; machines exchange status and requests through the hub every minute">
</picture>

- **On each machine,** fleetdeck reads its Claude Code sessions, opens them in
  tabs and restarts them after a crash. Its daemon syncs with the hub every minute.
- **The hub** is a private GitHub repo you own. Each machine publishes its
  sessions there, and requests for a session on another machine wait there.
- **Claude apps** get fleetdeck as tools. They reach this machine's sessions
  at once, and other machines' sessions through the hub.
- GitHub shows "recent pushes" on the hub's `board` and `status/*` branches.
  Ignore it: they hold live data and are never merged.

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
