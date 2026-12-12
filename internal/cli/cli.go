// Package cli is fleetdeck's command line: it parses the command and runs it.
package cli

import (
	"fmt"
	"os"
)

// Version is set at build time with -ldflags "-X github.com/0aub/fleetdeck/internal/cli.Version=v0.1.0".
var Version = "dev"

// Run runs one fleetdeck command and returns the process exit code.
func Run(args []string) int {
	if len(args) == 0 {
		fmt.Println("fleetdeck", Version)
		return 0
	}
	switch args[0] {
	case "version", "--version", "-v":
		fmt.Println("fleetdeck", Version)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "fleetdeck: unknown command %q\n", args[0])
		return 2
	}
}
