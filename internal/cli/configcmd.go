package cli

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/fleet"
	"github.com/0aub/fleetdeck/internal/ui"
)

// cmdConfig shows this machine's settings, or changes one:
// machine NAME, sharing full|status, recent-days N.
func cmdConfig(args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if len(args) == 0 {
		label := func(s string) string { return ui.Dim(ui.Pad(s, 14)) }
		fmt.Printf("  %s%s\n", label("machine"), cfg.Machine)
		fmt.Printf("  %s%s\n", label("hub"), orDefault(cfg.Hub, "-"))
		fmt.Printf("  %s%s\n", label("sharing"), cfg.Sharing)
		fmt.Printf("  %s%d\n", label("recent-days"), cfg.RecentDays)
		fmt.Printf("  %s%s\n", label("file"), ui.Dim(config.Path()))
		return nil
	}
	if len(args) != 2 {
		return usagef("usage: fleetdeck config [machine NAME | sharing full|status | recent-days N]")
	}
	key, val := args[0], strings.TrimSpace(args[1])
	switch key {
	case "machine":
		name := strings.ToLower(val)
		if err := fleet.CheckName(name); err != nil {
			return usagef("machine %s", err)
		}
		cfg.Machine = name
	case "sharing":
		if val != config.ShareFull && val != config.ShareStatus {
			return usagef("sharing is %q (state and latest replies) or %q (state only)", config.ShareFull, config.ShareStatus)
		}
		cfg.Sharing = val
	case "recent-days":
		n, err := strconv.Atoi(val)
		if err != nil || n < 1 || n > 90 {
			return usagef("recent-days is a number from 1 to 90")
		}
		cfg.RecentDays = n
	default:
		return usagef("unknown setting %q (machine, sharing, recent-days)", key)
	}
	if err := cfg.Save(); err != nil {
		return err
	}
	fmt.Printf("  %s %s is now %s\n", ui.Fg(ui.Green, "✓"), key, ui.Bold(val))
	return nil
}
