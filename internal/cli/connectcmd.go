package cli

import (
	"fmt"

	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/connect"
	"github.com/0aub/fleetdeck/internal/launch"
	"github.com/0aub/fleetdeck/internal/ui"
)

// cmdConnect gives a Claude app the fleet tools by adding fleetdeck's MCP
// server to its settings.
func cmdConnect(args []string) error {
	rest, opts, err := flags(args, "print")
	if err != nil {
		return err
	}
	if opts["print"] != "" {
		return mcpConfig(opts["as"]) // the settings to add by hand
	}
	app := "desktop"
	if len(rest) > 0 {
		app = rest[0]
	}
	as := opts["as"]
	switch app {
	case "desktop":
		return connectDesktop(as)
	case "claude-code", "code":
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		if err := connect.ClaudeCode(launch.ClaudeBin(cfg), as); err != nil {
			return err
		}
		fmt.Printf("  %s added fleetdeck to Claude Code · new sessions get the fleet tools\n", ui.Fg(ui.Green, "✓"))
		return nil
	}
	return usagef("usage: fleetdeck connect [desktop | claude-code] [--as CONTROLLER] [--print]")
}

func connectDesktop(as string) error {
	paths, err := connect.DesktopConfigs()
	if err != nil {
		return err
	}
	e := connect.EntryFor(as)
	for _, p := range paths {
		backup, err := connect.Desktop(p, e)
		if err != nil {
			return err
		}
		fmt.Printf("  %s added fleetdeck to the Claude desktop app\n", ui.Fg(ui.Green, "✓"))
		fmt.Println(ui.Dim("    " + p))
		if backup != "" {
			fmt.Println(ui.Dim("    your previous settings: " + backup))
		}
	}
	fmt.Println()
	fmt.Println("  Quit the desktop app fully (tray icon > Quit) and open it again.")
	fmt.Println(`  Then ask any chat: "What are my Claude Code sessions doing?"`)
	if as == "" {
		fmt.Println(ui.Dim("  Its chats can reach every session. To limit them: fleetdeck connect desktop --as NAME"))
	}
	fmt.Println()
	fmt.Println("  To use it from your phone or claude.ai, link a chat to this computer once:")
	fmt.Println("  open the chat in the desktop app, choose + > Add folder, and pick an empty folder.")
	fmt.Println(ui.Dim("  The chat then reaches every machine on your hub while this one is on."))
	return nil
}
