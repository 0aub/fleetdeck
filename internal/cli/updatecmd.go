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
	tag, err := update.To(launch.Self(), Version)
	switch {
	case errors.Is(err, update.ErrUpToDate):
		sp.Done(true, "you have the latest ("+Version+")")
		return nil
	case err != nil:
		sp.Done(false, "update failed")
		return err
	}
	sp.Done(true, "updated "+Version+" → "+tag)
	if _, running := daemon.Running(); running {
		if _, err := daemon.Stop(); err == nil {
			if _, err := daemon.Start(launch.Self()); err == nil {
				fmt.Println(ui.Dim("  restarted the daemon on the new version"))
			}
		}
	}
	return nil
}

// removeOldBinary deletes the copy a Windows update leaves behind.
func removeOldBinary() { os.Remove(launch.Self() + ".old") }
