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
	case "agy", "antigravity":
		path := connect.AntigravityConfigPath()
		backup, err := connect.Antigravity(path, connect.LocalEntryFor(as))
		if err != nil {
			return err
		}
		fmt.Printf("  %s added fleetdeck to Antigravity CLI\n", ui.Fg(ui.Green, "✓"))
		fmt.Println(ui.Dim("    " + path))
		if backup != "" {
			fmt.Println(ui.Dim("    your previous settings: " + backup))
		}
		return nil
	case "codex":
		path := connect.CodexConfigPath()
		backup, err := connect.Codex(path, connect.LocalEntryFor(as))
		if err != nil {
			return err
		}
		fmt.Printf("  %s added fleetdeck to Codex CLI\n", ui.Fg(ui.Green, "✓"))
		fmt.Println(ui.Dim("    " + path))
		if backup != "" {
			fmt.Println(ui.Dim("    your previous settings: " + backup))
		}
		return nil
	case "agent", "muse", "personal":
		return connectPersonalAgent(as)
	}
	return usagef("usage: fleetdeck connect [desktop | claude-code | agy | codex | agent | link] [--as CONTROLLER] [--folder PATH] [--print]")
}

func connectPersonalAgent(as string) error {
	cfg, _ := config.Load()
	ctl := as
	if ctl == "" {
		ctl = "muse"
	}
	fmt.Println(ui.Bold("  Connect Meta Muse or any personal agent to fleetdeck"))
	fmt.Println()
	fmt.Println("  " + ui.Bold("Option 1 · Zero-server Cloud Mode (through your private GitHub hub)"))
	fmt.Println(ui.Dim("  No open ports or tunnels on your machines. Works from Meta Muse Secure VM, ChatGPT, or mobile:"))
	fmt.Println("    1. Register a scoped controller:  " + ui.Bold(fmt.Sprintf("fleetdeck controller add %s \"*\"", ctl)))
	fmt.Println("    2. Paste the controller prompt:   " + ui.Bold("fleetdeck controller prompt "+ctl))
	if cfg.Hub != "" {
		fmt.Println("    3. Or export a GitHub OpenAPI 3.1 Custom Connector spec:")
		fmt.Println("       " + ui.Bold(fmt.Sprintf("fleetdeck serve --openapi-github --as %s > fleetdeck-github-openapi.json", ctl)))
	}
	fmt.Println()
	fmt.Println("  " + ui.Bold("Option 2 · Live Real-Time Gateway (REST + OpenAPI 3.1 + Streamable HTTP MCP)"))
	fmt.Println(ui.Dim("  Ideal for local agents (Hermes, OpenClaw) or remote agents over Tailscale Funnel / Cloudflare Tunnel:"))
	serve := "fleetdeck serve"
	if as != "" {
		serve += " --as " + as
	}
	fmt.Println("    " + ui.Bold(serve))
	fmt.Println(ui.Dim("    Exposes /openapi.json (for Meta Muse Custom Connectors) and POST /mcp (Streamable HTTP MCP) with Bearer auth."))
	return nil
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
