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
}

var commands []command

func init() {
	commands = []command{
		{name: "init", short: "set up this machine step by step (start here)", run: cmdInit},
		{name: "home", short: "the summary screen, printed once", run: func([]string) error { return cmdHome() }},
		{name: "status", aliases: []string{"st"}, usage: "[--local] [--json]",
			short: "the board: every session, its project and state",
			long:  "Shows every Claude Code session active in the last few days, grouped by project.\nSessions waiting for you are listed first. With a hub, other machines are\nincluded from the last sync; --local shows only this machine. --json prints JSON.",
			run:   cmdStatus},
		{name: "watch", usage: "[--local] [--every 5s]",
			short: "keep the board on screen, redrawn every 2 seconds",
			run:   cmdWatch},
		{name: "dashboard", usage: "[--port 4747] [--no-open]",
			short: "the board as a web page on this machine, with buttons to steer sessions",
			run:   cmdDashboard},
		{name: "list", aliases: []string{"ls"}, usage: "[--json]",
			short: "sessions as a plain table, with their ids",
			run:   cmdList},
		{name: "adopt", usage: "SESSION [--name NAME] [--project PROJECT]",
			short: "manage a seen session under a permanent name",
			long:  "SESSION is the name shown on the board, a session id, or its first 6+ characters.\nWithout --name, fleetdeck keeps the name shown on the board.",
			run:   cmdAdopt},
		{name: "rm", aliases: []string{"remove"}, usage: "NAME",
			short: "stop managing a session (the conversation is kept)",
			run:   cmdRemove},
		{name: "set", usage: "NAME project PROJECT",
			short: "put a managed session under another project",
			long:  "Use it for sessions started in a folder above several repositories.\nTo label everything started in a folder, put a .fleetdeck file there with \"project: NAME\".",
			run:   cmdSet},
		{name: "color", usage: "PROJECT COLOR",
			short: "change a project's color (a name like blue, or #RRGGBB)",
			run:   cmdColor},
		{name: "controller", usage: "[list | add NAME [SCOPE...] | rm NAME | prompt NAME]",
			short: "choose which Claude chats may steer which sessions",
			long:  "SCOPE patterns: \"*\" (all), \"my-app-*\" (names), \"project:my-app\" (a project), \"!name\" (exclude).\nadd prints the message to paste into the chat. prompt prints it again.",
			run:   cmdController},
		{name: "connect", usage: "[desktop | claude-code] [--as CONTROLLER]",
			short: "give the Claude desktop app (or Claude Code) tools to see and steer your sessions",
			run:   cmdConnect},
		{name: "mcp", usage: "[--as CONTROLLER] | config [--as CONTROLLER]",
			short: "serve fleetdeck as tools for the Claude desktop app or Claude Code (MCP)",
			long:  "`fleetdeck mcp config` prints how to add it to the Claude desktop app and Claude Code.\nWith --as, it acts as that controller and only reaches its scope.",
			run:   cmdMCP},
		{name: "send", usage: `SESSION "message"`, short: "send a message to a session on any machine", run: cmdSend},
		{name: "nudge", usage: "SESSION", short: "tell a session to read its messages and carry on", run: cmdNudge},
		{name: "autostart", usage: "[on | off | status]",
			short: "reopen your sessions and start the daemon when you sign in",
			run:   cmdAutostart},
		{name: "daemon", usage: "[start | stop | restart | status | log]",
			short: "the background helper that syncs every minute and restarts crashed sessions",
			run:   cmdDaemon},
		{name: "up", usage: "[--quiet]",
			short: "open every managed session that isn't running (after a crash or reboot)",
			long:  "Paused sessions (ones you stopped with `fleetdeck stop`) are left alone.\nRestored sessions get the restore message so they pick up their work.",
			run:   cmdUp},
		{name: "start", usage: "NAME", short: "open a managed session", run: cmdStart},
		{name: "stop", usage: "NAME", short: "stop a managed session and pause it", run: cmdStop},
		{name: "restart", usage: "NAME", short: "restart a managed session", run: cmdRestart},
		{name: "run-session", usage: "NAME", short: "run a session inside its tab (used by fleetdeck)", run: cmdRunSession, hidden: true},
		{name: "hub", usage: "[connect OWNER/REPO [--create]]",
			short: "show the hub, or connect this machine to one",
			long:  "The hub is a private git repo shared by your machines and read by your Claude chats.\n--create makes a new private GitHub repo with the GitHub CLI (gh).",
			run:   cmdHub},
		{name: "sync", usage: "[--loop]",
			short: "sync with the hub once (or every minute with --loop)",
			run:   cmdSync},
		{name: "config", usage: "[machine NAME | sharing full|status | recent-days N]",
			short: "show or change this machine's settings",
			long:  "sharing full: the hub gets each session's state and latest reply.\nsharing status: only names, projects, states and times leave this machine.",
			run:   cmdConfig},
		{name: "doctor", short: "check what fleetdeck needs, and why a session doesn't show", run: cmdDoctor},
		{name: "update", usage: "[--check | --from FILE]", short: "install the latest release, or a build you were sent", run: cmdUpdate},
		{name: "version", short: "print the version", run: cmdVersion},
		{name: "help", usage: "[COMMAND]", short: "help for fleetdeck or one command", run: cmdHelp},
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
		if ui.IsTerminal(os.Stdin) && ui.IsTerminal(os.Stdout) && os.Getenv("FLEETDECK_PLAIN") == "" {
			return report(cmdTUI())
		}
		return report(cmdHome())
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
	fmt.Fprintln(w, "fleetdeck "+Version+": let any Claude chat see and steer your Claude Code sessions")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, "  fleetdeck                 home screen")
	fmt.Fprintln(w, "  fleetdeck COMMAND [ARGS]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Commands:")
	list := make([]command, 0, len(commands))
	for _, c := range commands {
		if !c.hidden {
			list = append(list, c)
		}
	}
	for _, c := range list {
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
