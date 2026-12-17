// Command fleetdeck lets any Claude chat see and steer your Claude Code
// sessions, on every machine you own.
package main

import (
	"os"
	_ "time/tzdata" // zone names work on Windows too (config time-zone)

	"github.com/0aub/fleetdeck/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:]))
}
