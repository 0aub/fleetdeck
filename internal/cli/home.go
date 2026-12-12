package cli

import (
	"fmt"
	"os"

	"github.com/0aub/fleetdeck/internal/fleet"
	"github.com/0aub/fleetdeck/internal/ui"
)

// cmdHome is what plain `fleetdeck` shows: the banner, this machine's
// summary and the commands you need most.
func cmdHome() error {
	ui.RevealBanner(os.Stdout, Version)
	fmt.Println()

	st, err := loadState()
	if err != nil {
		return err
	}
	managed, waiting := 0, 0
	for _, e := range st.entries {
		if e.Managed {
			managed++
		}
		if e.State == fleet.Waiting {
			waiting++
		}
	}
	hub := ui.Dim("not set up yet")
	if st.cfg.Hub != "" {
		hub = "github.com/" + st.cfg.Hub
	}
	label := func(s string) string { return ui.Dim(ui.Pad(s, 10)) }
	fmt.Printf("  %s%s\n", label("machine"), st.cfg.Machine)
	fmt.Printf("  %s%s\n", label("hub"), hub)
	line := fmt.Sprintf("%d seen · %d managed", len(st.entries), managed)
	if waiting > 0 {
		line += " · " + ui.Fg(ui.Yellow, fmt.Sprintf("%d waiting for you", waiting))
	}
	fmt.Printf("  %s%s\n\n", label("sessions"), line)

	cmd := func(c, what string) { fmt.Printf("  %s %s\n", ui.Pad(ui.Fg(ui.AccentA, c), 24), ui.Dim(what)) }
	cmd("fleetdeck status", "the board")
	cmd("fleetdeck adopt NAME", "manage a seen session")
	cmd("fleetdeck color P C", "change a project's color")
	cmd("fleetdeck help", "everything else")
	fmt.Println()
	return nil
}
