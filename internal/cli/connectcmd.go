package cli

import (
	"bufio"
	"fmt"
	"os"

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
		var in *bufio.Reader
		if ui.IsTerminal(os.Stdin) {
			in = bufio.NewReader(os.Stdin)
		}
		return connectDesktop(as, in, opts["folder"])
	case "link":
		var in *bufio.Reader
		if ui.IsTerminal(os.Stdin) {
			in = bufio.NewReader(os.Stdin)
		}
		return linkFolder(in, opts["folder"])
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
	return usagef("usage: fleetdeck connect [desktop | link | claude-code] [--as CONTROLLER] [--folder PATH] [--print]")
}

func connectDesktop(as string, in *bufio.Reader, folder string) error {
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
	return linkFolder(in, folder)
}

// linkFolder makes the folder a chat is linked to, so the chat can use
// fleetdeck from a phone or the web, and says how to link it. It asks
// where, with a default, when it can.
func linkFolder(in *bufio.Reader, folder string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if folder == "" {
		def := cfg.LinkFolder
		if def == "" {
			def = connect.DefaultLinkFolder()
		}
		folder = def
		if in != nil {
			fmt.Println("  To use fleetdeck from your phone or claude.ai, a chat is linked to this computer")
			fmt.Println("  through a folder. fleetdeck makes it; keep nothing else in it.")
			folder = ask(in, "Folder", def)
		}
	}
	shown, err := connect.MakeLinkFolder(folder)
	if err != nil {
		return fmt.Errorf("couldn't make the link folder: %w", err)
	}
	if shown != cfg.LinkFolder {
		cfg.LinkFolder = shown
		if err := cfg.Save(); err != nil {
			return err
		}
	}
	fmt.Printf("  %s link folder: %s\n", ui.Fg(ui.Green, "✓"), ui.Bold(shown))
	fmt.Println("  Link a chat once: open it in the desktop app, choose + > Add folder, pick that folder.")
	fmt.Println(ui.Dim("  It then works from your phone and the web while this computer and the app are on."))
	return nil
}
