# fleetdeck

**Let any Claude chat see and steer your Claude Code sessions, on every machine you own.**

> Work in progress. The first release is planned for December 2026.
> See [ROADMAP.md](ROADMAP.md).

Claude Code sessions run on your machines. Claude chats (Claude Duet, claude.ai,
the desktop app) run in the cloud and can't reach them. fleetdeck connects the
two through a private GitHub repo that you own:

- **See** every session on every machine: project, state, latest reply
- **Steer** them from any Claude chat: message, nudge, restart, stop
- **Scope** each chat to some sessions or all of them
- **Keep them alive**: restart after crashes, start at login

Nothing goes to the fleetdeck author. Your sessions' data only goes to your
own private hub repo, and you choose per machine whether replies are shared or
only states.

## What works today

```
fleetdeck            home screen
fleetdeck status     the board: every session, grouped by project
fleetdeck list       sessions as a table, with ids
fleetdeck adopt X    manage a session under a permanent name
fleetdeck rm NAME    stop managing it (the conversation is kept)
fleetdeck set NAME project P   move it under another project
fleetdeck color P blue         change a project's color
```

Build from source (Go 1.22+):

```
git clone https://github.com/0aub/fleetdeck
cd fleetdeck
make build        # ./dist/fleetdeck
```

## License

MIT
