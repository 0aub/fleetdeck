# Getting started with fleetdeck

This guide is for you if you are new to Claude Code, Claude Duet or fleetdeck.
By the end you will have one project run by a lead session with a few workers
under it, and you will steer all of it from a single chat.

## The idea in one minute

A **Claude Code session** is one Claude working in one folder on your
computer. One session is fine for a small task. A bigger project goes faster
with several sessions working side by side, but then you have to keep track
of all of them.

fleetdeck organizes them like a small team:

- **The lead** is the session you talk to. It splits the work, briefs the
  workers, checks what they hand back, and decides small things itself.
- **Workers** each take a piece of the work. They report to the lead, not to
  you.
- **You** hear only about what needs you: spending money, steps that can't be
  undone, legal or security risk, and changes to what users see.

Every session also keeps a three-line **status note**, so you can see what
the whole team is doing at a glance, from your computer or your phone.

## Words you will see

| Word | Meaning |
|---|---|
| Session | One Claude Code conversation, working in one folder |
| Lead | The session that runs a project and briefs the others |
| Worker | A session under a lead (fleetdeck also calls it a child) |
| Managed | A session fleetdeck keeps running: fixed name, reopened after a crash or reboot |
| Remote Control | Lets the Claude app on your phone or the web reach a session on your computer |
| Claude Duet | The Claude app's view of your Claude Code sessions, where you can talk to them |
| Hub | A private GitHub repo you own, where your machines share status |
| Status note | Three lines each session keeps: doing, stuck, needs |
| The map | fleetdeck's app: every project, its lead and workers, and their notes |

## Before you start

- **Claude Code**, installed and signed in. Run `claude` once in a terminal
  to check. Keep it current with `claude update`.
- **A GitHub account**, for the hub. The
  [GitHub CLI](https://cli.github.com) makes setup easier but isn't required.
- **git.**

## Step 1: install and set up

```sh
curl -fsSL https://raw.githubusercontent.com/0aub/fleetdeck/main/install.sh | sh
fleetdeck init
```

On Windows without WSL, install with PowerShell instead:

```powershell
irm https://raw.githubusercontent.com/0aub/fleetdeck/main/install.ps1 | iex
```

`init` asks five short questions. On your first machine:

1. **This machine:** a name for it, and what it shares. Choose `full` on your
   own computer and `status` on a work machine whose content shouldn't
   leave it.
2. **The hub:** choose "make a new hub". If GitHub isn't signed in, it opens
   the sign-in for you.
3. **Sessions to manage:** pick any sessions you already have, or none.
4. **Claude:** say yes to both. The desktop app gets fleetdeck's tools, and
   Claude Code gets them too, which is how a lead and its workers message
   each other.
5. **Start on sign-in:** yes, so your sessions come back after a reboot.

Check everything with:

```sh
fleetdeck doctor
```

## Step 2: make a lead and its workers

Pick the project's folder and make the lead first:

```sh
fleetdeck new shop-lead ~/code/shop
```

Then the workers, each under the lead (Claude Code by default, or OpenAI
Codex and Google Antigravity with `--engine`):

```sh
fleetdeck new shop-api ~/code/shop --engine codex --under shop-lead
fleetdeck new shop-web ~/code/shop --engine agy --under shop-lead
fleetdeck new shop-tests ~/code/shop --under shop-lead
```

Each command starts a session with its name, its role and its status note.
Codex and Antigravity workers run headless turns in the background (with
`--sandbox safe` by default, or `--sandbox read-only` for reviewers) and
automatically forward their answers and status notes back to `shop-lead`.
You can add or remove workers at any time.

Tips:

- **Name sessions by their job,** like `shop-api`, not `worker-2`. You will
  read these names every day.
- **Start with two or three workers.** More workers means more for the lead
  to coordinate, and they share your Claude usage.
- **Workers in the same folder share the same files.** Give each one a
  separate area (for example the API and the web pages), or give each one
  its own git worktree, so they don't edit the same file at once.

Already have sessions? Manage them with `a` in the app, then put each one
under its lead:

```sh
fleetdeck parent shop-api shop-lead
```

## Step 3: give the lead the job

Talk only to the lead. Open the map:

```sh
fleetdeck
```

Select `shop-lead`, press `m`, and write the brief. Or from the terminal:

```sh
fleetdeck send shop-lead "Build the checkout page. shop-api does the payment endpoint, shop-web the page, shop-tests the end-to-end test. Ask me before choosing a payment provider."
```

A good brief says:

- **the goal,** in one or two sentences;
- **who does what,** if you have a preference (otherwise the lead decides);
- **what needs you,** such as "ask me before anything that costs money".

From there the lead briefs each worker, reviews what they report back, and
comes to you only when something needs you.

## Step 4: steer it from Duet or any chat

You don't need to stay at your computer.

**Claude Duet, or the Code tab of the Claude app.** Every managed session
runs Remote Control under its name, so it shows up there by itself. Allow
Duet access to your Claude Code sessions once, then talk to the lead
directly, from your computer, the web or your phone.

**Any Claude chat in the desktop app.** After step 1, its chats have the
fleet tools. Try:

- "Which of my sessions need me?"
- "What is shop-lead doing?"
- "Tell shop-lead the payment provider is approved."
- "Restart shop-tests."

To use these tools from your phone too, open the chat in the desktop app
once, choose **+ > Add folder**, and pick the `fleetdeck-link` folder that
setup made.

**Meta Muse, Antigravity, Codex, or any personal agent.**

- Give Antigravity CLI or Codex CLI the fleet tools locally with
  `fleetdeck connect agy` or `fleetdeck connect codex`.
- For **Meta Muse** (or any cloud/mobile personal agent), run
  `fleetdeck connect agent`: either steer through your private GitHub hub with
  zero open ports (`fleetdeck controller add muse "*-lead"` and
  `fleetdeck serve --openapi-github --as muse`), or run the live HTTP gateway
  (`fleetdeck serve --as muse`) for real-time OpenAPI 3.1 REST and Streamable
  HTTP MCP (`/mcp`).

## Step 5: a normal day

1. **Open the map** (`fleetdeck`) or ask a chat "what needs me?".
2. **Answer what needs you,** top first. The map shows each session's
   "needs" line first, then "stuck", then "doing".
3. **Leave the rest to the lead.** If a session looks stuck, select it and
   press `n` to nudge it, or `r` to restart it. A restart continues the same
   conversation.

The keys you will use most:

| Key | Does |
|---|---|
| `↑` `↓` | move between sessions |
| `Enter` | read a session's whole latest reply |
| `m` | message it |
| `n` | nudge it to read its messages and carry on |
| `r` / `s` | restart / stop or start it |
| `e` | rename it |
| `Tab` | switch between the map, all sessions and activity |

## Why the status notes matter

Each session keeps three lines up to date:

```
doing: writing the payment endpoint
stuck: nothing
needs: your choice of payment provider
```

- **You never read long transcripts** to find out where things stand.
- **What needs you comes first,** on the map and in `STATUS.md`, with how
  long it has waited.
- **Stale notes are flagged.** If a session kept working for two hours
  without updating its note, the map says so, so you don't trust old news.
- **One page for everything:** fleetdeck gathers every note from every
  machine into `STATUS.md` in your hub. Any Claude chat can read it and
  answer "what's going on?" in a few lines.
- **Private by design:** notes are short plain sentences, never code or file
  contents, and they stay out of your project's git history.

## More machines

On each other computer, install fleetdeck and join the same hub:

```sh
fleetdeck init --join your-github-name/fleet-hub
```

The first machine's setup prints this exact command. Machines sync every
minute. A lead on one machine can have workers on another.

## When something looks wrong

| You see | Do |
|---|---|
| Anything odd | `fleetdeck doctor` checks it all and says how to fix it |
| A machine shows "disconnected" | Run `fleetdeck up` on that machine. It may also be asleep |
| A session shows the old name after a rename | Restart it with `r` |
| Workers don't report to the lead | Restart them with `r` once, so they pick up fleetdeck's tools |
| "too old" message about Claude Code | `claude update`, or install the standalone version: `curl -fsSL https://claude.ai/install.sh \| bash` |
| A session's note is marked stale | Nudge it with `n` |

## Cheat sheet

```sh
fleetdeck                         # open the map
fleetdeck new NAME FOLDER         # a new lead
fleetdeck new NAME FOLDER --under LEAD   # a new worker
fleetdeck parent NAME LEAD        # put an existing session under a lead
fleetdeck send NAME "message"     # message a session on any machine
fleetdeck up                      # start every managed session
fleetdeck rename OLD NEW          # rename a session
fleetdeck doctor                  # check everything
fleetdeck update                  # get the latest version
```
