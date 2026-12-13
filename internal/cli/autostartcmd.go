package cli

import (
	"fmt"

	"github.com/0aub/fleetdeck/internal/autostart"
	"github.com/0aub/fleetdeck/internal/ui"
)

// cmdAutostart turns on or off running `fleetdeck up` at sign-in.
func cmdAutostart(args []string) error {
	sub := "status"
	if len(args) > 0 {
		sub = args[0]
	}
	env, err := autostart.Detect()
	if err != nil {
		return err
	}
	p := autostart.PlanFor(env)
	switch sub {
	case "on":
		if err := autostart.On(p); err != nil {
			return err
		}
		fmt.Printf("  %s autostart on: %s\n", ui.Fg(ui.Green, "✓"), p.Kind)
		fmt.Println(ui.Dim("    " + p.Path))
		if p.Note != "" {
			fmt.Println(ui.Dim("    " + p.Note))
		}
	case "off":
		was, err := autostart.Off(p)
		if err != nil {
			return err
		}
		if was {
			fmt.Printf("  %s autostart off\n", ui.Fg(ui.Green, "✓"))
		} else {
			fmt.Println("  Autostart was already off.")
		}
	case "status":
		if autostart.IsOn(p) {
			fmt.Printf("  %s autostart on · %s\n", ui.Fg(ui.Green, "▌"), ui.Dim(p.Path))
		} else {
			fmt.Printf("  %s autostart off · turn it on: fleetdeck autostart on\n", ui.Fg(ui.OffGray, "▌"))
		}
	default:
		return usagef("usage: fleetdeck autostart [on | off | status]")
	}
	return nil
}
