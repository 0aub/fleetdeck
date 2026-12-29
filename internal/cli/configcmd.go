package cli

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/fleet"
	"github.com/0aub/fleetdeck/internal/ui"
)

// cmdConfig shows this machine's settings, or changes one.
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
		fmt.Printf("  %s%s\n", label("time-zone"), zoneName(cfg))
		fmt.Printf("  %s%s\n", label("launch"), cfg.Launch)
		fmt.Printf("  %s%s\n", label("claude-args"), orDefault(strings.Join(cfg.ClaudeArgs, " "), "-"))
		fmt.Printf("  %s%s\n", label("claude"), orDefault(cfg.ClaudeBin, "from PATH"))
		update := "on"
		if cfg.SkipClaudeUpdate {
			update = "off"
		}
		fmt.Printf("  %s%s\n", label("claude-update"), update)
		fmt.Printf("  %s%s\n", label("codex"), orDefault(cfg.CodexBin, "from PATH"))
		fmt.Printf("  %s%s\n", label("codex-args"), orDefault(strings.Join(cfg.CodexArgs, " "), "-"))
		fmt.Printf("  %s%s\n", label("agy"), orDefault(cfg.AgyBin, "from PATH"))
		fmt.Printf("  %s%s\n", label("agy-args"), orDefault(strings.Join(cfg.AgyArgs, " "), "-"))
		fmt.Printf("  %s%s\n", label("listen"), orDefault(cfg.ListenAddr, "127.0.0.1:8420"))
		fmt.Printf("  %s%s\n", label("file"), ui.Dim(config.Path()))
		return nil
	}
	if len(args) > 0 && args[0] == "color" {
		return cmdColor(args[1:])
	}
	if len(args) != 2 {
		return usagef(`usage: fleetdeck config [machine NAME | sharing full|status | recent-days N | time-zone ZONE | launch tabs|background | claude-args "FLAGS" | claude PATH | claude-update on|off | codex PATH | codex-args "FLAGS" | agy PATH | agy-args "FLAGS" | listen ADDR | color PROJECT COLOR]`)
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
	case "time-zone":
		if val == "local" {
			val = ""
		} else if _, err := time.LoadLocation(val); err != nil {
			return usagef("time-zone is a zone name like Europe/London or America/New_York, or local")
		}
		cfg.TimeZone = val
	case "recent-days":
		n, err := strconv.Atoi(val)
		if err != nil || n < 1 || n > 90 {
			return usagef("recent-days is a number from 1 to 90")
		}
		cfg.RecentDays, cfg.RecentDaysSet = n, true
	case "launch":
		if val != config.LaunchTabs && val != config.LaunchBackground {
			return usagef("launch is %q (a terminal tab per session) or %q (Claude Code background sessions)", config.LaunchTabs, config.LaunchBackground)
		}
		cfg.Launch = val
	case "claude-args":
		cfg.ClaudeArgs = strings.Fields(val)
		for _, a := range cfg.ClaudeArgs {
			if a == "--resume" || a == "--session-id" || a == "--name" || a == "--remote-control" || a == "-p" || a == "--print" {
				return usagef("fleetdeck sets %s itself; leave it out", a)
			}
		}
	case "claude":
		cfg.ClaudeBin = val
	case "claude-update":
		if val != "on" && val != "off" {
			return usagef("claude-update is on or off")
		}
		cfg.SkipClaudeUpdate = val == "off"
	case "codex":
		cfg.CodexBin = val
	case "codex-args":
		cfg.CodexArgs = strings.Fields(val)
	case "agy", "antigravity":
		cfg.AgyBin = val
	case "agy-args":
		cfg.AgyArgs = strings.Fields(val)
	case "listen":
		cfg.ListenAddr = val
	default:
		return usagef("unknown setting %q (machine, sharing, recent-days, launch, claude-args, claude, claude-update, codex, codex-args, agy, agy-args, listen)", key)
	}
	if err := cfg.Save(); err != nil {
		return err
	}
	fmt.Printf("  %s %s is now %s\n", ui.Fg(ui.Green, "✓"), key, ui.Bold(val))
	return nil
}

func zoneName(cfg config.Config) string {
	if cfg.TimeZone != "" {
		return cfg.TimeZone
	}
	return "local (" + time.Now().Format("MST -07:00") + ")"
}
