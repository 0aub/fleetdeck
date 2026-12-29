// Package cli is fleetdeck's command line: it parses the command and runs it.
package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/0aub/fleetdeck/internal/claude"
	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/ui"
)

// Version is set at build time with -ldflags "-X github.com/0aub/fleetdeck/internal/cli.Version=v0.1.0".
var Version = "dev"

// command is one fleetdeck subcommand.
type command struct {
	name    string
	aliases []string
	usage   string // arguments, e.g. "NAME [--project P]"
	short   string // one line for the command list
	long    string // extra help text
	run     func(args []string) error
	hidden  bool
	group   string
}

var commands []command

func init() {
	commands = []command{
		// setup
		{name: "init", group: "Setup", usage: "[--join OWNER/REPO]", short: "set up this machine step by step (start here)",
			long: "On your first machine it makes your hub. On the others, --join OWNER/REPO joins the same hub.", run: cmdInit},
		{name: "connect", group: "Setup", usage: "[desktop | claude-code | agy | codex | agent | link] [--as CONTROLLER] [--folder PATH] [--print]",
			short: "give Claude, Antigravity, Codex or any personal agent the fleet tools",
			long:  "Adds fleetdeck to the app's settings, keeping a backup. --print shows the settings to add by hand instead.\nTargets: desktop (Claude app), claude-code, agy (Antigravity CLI), codex (Codex CLI), agent (Meta Muse & personal agents), link.\nWith --as, chats act as that controller and only reach its scope.\n`desktop` also makes the link folder. Add it to a chat in the desktop app (+ > Add folder)\nand that chat can use fleetdeck from your phone or the web.",
			run:   cmdConnect},
		{name: "serve", group: "Setup", usage: "[--listen ADDR] [--as CONTROLLER] [--public-url URL] [--print-openapi | --openapi-github]",
			short: "HTTP gateway (OpenAPI + Streamable MCP) for Meta Muse and personal agents",
			long:  "Serves /api/v1/* (REST JSON), /openapi.json (OpenAPI 3.1), and POST /mcp (Streamable HTTP MCP)\nprotected by a Bearer token in ~/.config/fleetdeck/api-token. Defaults to 127.0.0.1:8420.\n--print-openapi prints the REST OpenAPI spec; --openapi-github prints a zero-server GitHub API OpenAPI spec for your private hub.",
			run:   cmdServe},
		{name: "hub", group: "Setup", usage: "[connect OWNER/REPO [--create]]",
			short: "join your machines through a private GitHub repo",
			long:  "--create makes the repo as a private GitHub repo with the GitHub CLI (gh).",
			run:   cmdHub},
		{name: "autostart", group: "Setup", usage: "[on | off]",
			short: "reopen your sessions when you sign in",
			run:   cmdAutostart},

		// sessions
		{name: "status", group: "Sessions", aliases: []string{"st"}, usage: "[--local] [--json]",
			short: "print the board once (the app, for scripts)",
			run:   cmdStatus},
		{name: "adopt", group: "Sessions", usage: "SESSION [--name NAME] [--project PROJECT]",
			short: "manage a session: a fixed name, reopened after a crash",
			long:  "SESSION is the name on the board, a session id, or its first 6+ characters.\nFor a session started above several repos, --project says which one it belongs to.",
			run:   cmdAdopt},
		{name: "new", group: "Sessions", usage: "NAME FOLDER [--engine claude|codex|agy] [--sandbox safe|read-only|off] [--under LEAD] [--project NAME] [--prompt TEXT]",
			short: "make and start a new session: Claude, Codex or Antigravity",
			long:  "The session gets fixed name NAME, its status note and its role.\n--engine picks claude (default, with Remote Control), codex, or agy (Antigravity).\nCodex and Antigravity workers run headless turns (--sandbox defaults to safe) and report replies back to their lead automatically.\nWithout --under it is a lead; --prompt gives it a first message.",
			run:   cmdNew},
		{name: "parent", group: "Sessions", usage: "NAME LEAD|none",
			short: "set the lead a session works under (STATUS.md shows each lead, then its children)",
			run:   cmdParent},
		{name: "rename", group: "Sessions", usage: "NAME NEW-NAME",
			short: "rename a managed session, on this machine or another",
			long:  "Its conversation, project, lead and children stay the same. A running session shows the new name in Claude after its next restart.",
			run:   cmdRename},
		{name: "rm", group: "Sessions", usage: "NAME", short: "stop managing a session (its conversation is kept)", run: cmdRemove},
		{name: "up", group: "Sessions", usage: "[--quiet]",
			short: "open every managed session that isn't running",
			long:  "Sessions you stopped with `fleetdeck stop` stay paused until you start them.",
			run:   cmdUp},
		{name: "start", group: "Sessions", usage: "NAME", short: "open a managed session", run: cmdStart},
		{name: "stop", group: "Sessions", usage: "NAME", short: "stop a managed session and pause it", run: cmdStop},
		{name: "restart", group: "Sessions", usage: "NAME", short: "restart a managed session", run: cmdRestart},
		{name: "send", group: "Sessions", usage: `NAME "message"`, short: "message a session on any machine", run: cmdSend},
		{name: "nudge", group: "Sessions", usage: "NAME", short: "tell a session to read its messages and carry on", run: cmdNudge},

		// upkeep
		{name: "doctor", group: "Upkeep", short: "check everything, and why a session doesn't show", run: cmdDoctor},
		{name: "update", group: "Upkeep", usage: "[--check | --from FILE]", short: "install a new version", run: cmdUpdate},
		{name: "config", group: "Upkeep", usage: "[KEY VALUE]",
			short: "show or change this machine's settings",
			long:  "Keys: machine NAME · sharing full|status · recent-days N · launch tabs|background ·\nclaude-args \"FLAGS\" · claude PATH · claude-update on|off · codex PATH · codex-args \"FLAGS\" ·\nagy PATH · agy-args \"FLAGS\" · listen ADDR · color PROJECT COLOR\nsharing status: only names, projects and states leave this machine.",
			run:   cmdConfig},
		{name: "controller", group: "Upkeep", usage: "[list | add NAME [SCOPE...] | rm NAME | prompt NAME]",
			short: "limit which sessions a chat or personal agent may reach",
			long:  "SCOPE: \"*\" (all), \"web-*\" (names), \"project:web\", \"engine:codex\", \"!name\" (exclude).\nUse a controller with `fleetdeck connect desktop --as NAME` or `fleetdeck serve --as NAME`.\nprompt prints the setup message for Meta Muse or any chat that can write to GitHub.",
			run:   cmdController},
		{name: "daemon", group: "Upkeep", usage: "[start | stop | restart | log]",
			short: "the background helper (`up` and `init` start it)",
			run:   cmdDaemon},
		{name: "version", group: "Upkeep", short: "print the version", run: cmdVersion},
		{name: "help", group: "Upkeep", usage: "[COMMAND]", short: "help for fleetdeck or one command", run: cmdHelp},

		// used by fleetdeck itself
		{name: "mcp", usage: "[--as CONTROLLER]", short: "the tool server the Claude apps start", run: cmdMCP, hidden: true},
		{name: "run-session", usage: "NAME", short: "run a session inside its tab", run: cmdRunSession, hidden: true},
		{name: "run-turn", usage: "NAME", short: "run queued turns for a headless worker", run: cmdRunTurn, hidden: true},
	}
}

// Run runs one fleetdeck command and returns the process exit code.
func Run(args []string) int {
	if runtime.GOOS == "windows" {
		removeOldBinary()
	}
	claude.LoadCache(scanCachePath())
	defer saveScanCache()
	if len(args) == 0 {
		if ui.IsTerminal(os.Stdin) && ui.IsTerminal(os.Stdout) {
			return report(cmdTUI())
		}
		return report(cmdStatus(nil)) // piped or in a script: print the board
	}
	switch args[0] {
	case "-h", "--help":
		return report(cmdHelp(nil))
	case "-v", "--version":
		return report(cmdVersion(nil))
	}
	c, ok := lookup(args[0])
	if !ok {
		fmt.Fprintf(os.Stderr, "fleetdeck: unknown command %q. Run `fleetdeck help`.\n", args[0])
		return 2
	}
	for _, a := range args[1:] {
		if a == "-h" || a == "--help" {
			printCommandHelp(os.Stdout, c)
			return 0
		}
	}
	return report(c.run(args[1:]))
}

func lookup(name string) (command, bool) {
	for _, c := range commands {
		if c.name == name {
			return c, true
		}
		for _, a := range c.aliases {
			if a == name {
				return c, true
			}
		}
	}
	return command{}, false
}

// usageError is an error caused by wrong arguments; it exits with code 2.
type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

func usagef(format string, a ...any) error { return usageError{fmt.Sprintf(format, a...)} }

func report(err error) int {
	if err == nil {
		return 0
	}
	fmt.Fprintln(os.Stderr, "fleetdeck:", err)
	if _, ok := err.(usageError); ok {
		return 2
	}
	return 1
}

func cmdVersion([]string) error {
	fmt.Println("fleetdeck", Version)
	return nil
}

func cmdHelp(args []string) error {
	if len(args) > 0 {
		c, ok := lookup(args[0])
		if !ok {
			return usagef("unknown command %q", args[0])
		}
		printCommandHelp(os.Stdout, c)
		return nil
	}
	printHelp(os.Stdout)
	return nil
}

func printHelp(w io.Writer) {
	fmt.Fprintln(w, "fleetdeck "+Version+": see and steer your Claude Code sessions, from here or from any Claude chat")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "  fleetdeck               open the app: your sessions, live (arrows, enter, keys)")
	fmt.Fprintln(w, "  fleetdeck COMMAND       one of these:")
	group := ""
	for _, c := range commands {
		if c.hidden {
			continue
		}
		if c.group != group {
			group = c.group
			fmt.Fprintln(w)
			fmt.Fprintln(w, group)
		}
		fmt.Fprintf(w, "  %-11s %s\n", c.name, c.short)
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Run `fleetdeck help COMMAND` for details. Set NO_COLOR=1 to turn colors off.")
}

func printCommandHelp(w io.Writer, c command) {
	fmt.Fprintf(w, "Usage: fleetdeck %s %s\n\n%s\n", c.name, c.usage, c.short)
	if c.long != "" {
		fmt.Fprintln(w)
		fmt.Fprintln(w, c.long)
	}
	if len(c.aliases) > 0 {
		fmt.Fprintf(w, "\nAlso: %s\n", strings.Join(c.aliases, ", "))
	}
}

// flags splits args into positional arguments and --key value / --flag
// options. bools lists the options that take no value.
func flags(args []string, bools ...string) (pos []string, opts map[string]string, err error) {
	opts = map[string]string{}
	isBool := map[string]bool{}
	for _, b := range bools {
		isBool[b] = true
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "--") || a == "--" {
			pos = append(pos, a)
			continue
		}
		k, v, hasV := strings.Cut(strings.TrimPrefix(a, "--"), "=")
		switch {
		case isBool[k]:
			opts[k] = "true"
		case hasV:
			opts[k] = v
		case i+1 < len(args):
			opts[k] = args[i+1]
			i++
		default:
			return nil, nil, usagef("--%s needs a value", k)
		}
	}
	return pos, opts, nil
}

func scanCachePath() string { return filepath.Join(config.Dir(), "scan-cache.json") }

// saveScanCache keeps what this run parsed, so the next one starts fast.
func saveScanCache() {
	claude.SaveCache(scanCachePath(), func(p string, b []byte) error {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		return config.WriteFileAtomic(p, b, 0o600)
	})
}
