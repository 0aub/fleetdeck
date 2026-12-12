// Package cli is fleetdeck's command line: it parses the command and runs it.
package cli

import (
	"fmt"
	"io"
	"os"
	"strings"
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
		{name: "status", aliases: []string{"st"}, usage: "[--json]",
			short: "the board: every session, its project and state",
			long:  "Shows every Claude Code session active in the last few days, grouped by project.\nSessions waiting for you are listed first. --json prints the board as JSON.",
			run:   cmdStatus},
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
		{name: "version", short: "print the version", run: cmdVersion},
		{name: "help", usage: "[COMMAND]", short: "help for fleetdeck or one command", run: cmdHelp},
	}
}

// Run runs one fleetdeck command and returns the process exit code.
func Run(args []string) int {
	if len(args) == 0 {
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
		fmt.Fprintf(w, "  %-10s %s\n", c.name, c.short)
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
