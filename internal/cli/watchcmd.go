package cli

import (
	"os"
	"time"

	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/fleet"
	"github.com/0aub/fleetdeck/internal/syncer"
	"github.com/0aub/fleetdeck/internal/ui"
)

// cmdWatch opens the same screen as `fleetdeck` alone. Without a terminal
// (piped, in a script) it prints the board once.
func cmdWatch(args []string) error {
	_, opts, err := flags(args, "local")
	if err != nil {
		return err
	}
	if !ui.IsTerminal(os.Stdout) || !ui.IsTerminal(os.Stdin) {
		return statusView(os.Stdout, opts["local"] != "", ui.Width())
	}
	return cmdTUI()
}

// quietSync runs one sync round without printing, for watch.
func quietSync() string {
	cfg, err := config.Load()
	if err != nil {
		return "sync failed: " + err.Error()
	}
	if cfg.Hub == "" {
		return "no hub to sync with"
	}
	reg, err := fleet.LoadRegistry()
	if err != nil {
		return "sync failed: " + err.Error()
	}
	if _, err := syncer.Round(&cfg, reg, Version, syncer.Options{Requests: true}); err != nil {
		return "sync failed: " + err.Error()
	}
	return "synced at " + time.Now().Format("15:04:05")
}

func mustConfig() config.Config {
	cfg, _ := config.Load()
	return cfg
}
