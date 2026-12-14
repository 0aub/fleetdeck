package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/0aub/fleetdeck/internal/daemon"
	"github.com/0aub/fleetdeck/internal/launch"
	"github.com/0aub/fleetdeck/internal/ui"
	"github.com/0aub/fleetdeck/internal/update"
)

// cmdUpdate installs the latest release in place of this program.
func cmdUpdate(args []string) error {
	_, opts, err := flags(args, "check")
	if err != nil {
		return err
	}
	// the path to this program, read before it is replaced: afterwards the
	// running process only knows the old, removed file
	self := launch.Self()
	if src := opts["from"]; src != "" {
		v, err := update.FromFile(src, self)
		if err != nil {
			return err
		}
		fmt.Printf("  %s installed %s (was %s)\n", ui.Fg(ui.Green, "✓"), v, Version)
		restartDaemon(self)
		return nil
	}
	if opts["check"] != "" {
		tag, err := update.Latest()
		if err != nil {
			return err
		}
		if update.Newer(tag, Version) {
			fmt.Printf("  %s is out (you have %s) · fleetdeck update\n", ui.Bold(tag), Version)
		} else {
			fmt.Printf("  %s you have the latest (%s)\n", ui.Fg(ui.Green, "✓"), Version)
		}
		return nil
	}
	sp := ui.StartSpinner("checking for a new release …")
	tag, err := update.To(self, Version)
	switch {
	case errors.Is(err, update.ErrUpToDate):
		sp.Done(true, "you have the latest ("+Version+")")
		return nil
	case err != nil:
		sp.Done(false, "update failed")
		return err
	}
	sp.Done(true, "updated "+Version+" → "+tag)
	restartDaemon(self)
	return nil
}

// restartDaemon moves a running daemon onto the new program.
func restartDaemon(self string) {
	if _, running := daemon.Running(); !running {
		return
	}
	if _, err := daemon.Stop(); err == nil {
		if _, err := daemon.Start(self); err != nil {
			fmt.Println(ui.Fg(ui.Red, "  couldn't restart the daemon: "+err.Error()+" (fleetdeck daemon start)"))
		} else {
			fmt.Println(ui.Dim("  restarted the daemon on the new version"))
		}
	}
}

// removeOldBinary deletes the copy a Windows update leaves behind.
func removeOldBinary() { os.Remove(launch.Self() + ".old") }
