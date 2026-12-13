package cli

import (
	"fmt"
	"os"
	"strings"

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
		hub = st.cfg.Hub
		if !strings.Contains(hub, "//") && !strings.HasPrefix(hub, "/") {
			hub = "github.com/" + hub
		}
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
	if st.cfg.Hub == "" && managed == 0 {
		cmd("fleetdeck init", "set up this machine step by step")
	}
	cmd("fleetdeck watch", "keep the board open")
	cmd("fleetdeck dashboard", "the board in your browser")
	cmd("fleetdeck up", "open your managed sessions")
	cmd("fleetdeck help", "everything else")
	fmt.Println()
	return nil
}
