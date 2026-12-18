package cli

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/daemon"
	"github.com/0aub/fleetdeck/internal/fleet"
	"github.com/0aub/fleetdeck/internal/launch"
	"github.com/0aub/fleetdeck/internal/syncer"
	"github.com/0aub/fleetdeck/internal/ui"
)

// cmdDaemon starts, stops or shows the background daemon. With
// --foreground it is the daemon itself.
func cmdDaemon(args []string) error {
	rest, opts, err := flags(args, "foreground")
	if err != nil {
		return err
	}
	if opts["foreground"] != "" {
		return runDaemon()
	}
	sub := "status"
	if len(rest) > 0 {
		sub = rest[0]
	}
	switch sub {
	case "start":
		pid, err := daemon.Start(launch.Self())
		if err != nil {
			return err
		}
		fmt.Printf("  %s daemon running (pid %d) · log: %s\n", ui.Fg(ui.Green, "✓"), pid, daemon.LogPath())
	case "stop":
		ok, err := daemon.Stop()
		if err != nil {
			return err
		}
		if ok {
			fmt.Printf("  %s daemon stopped\n", ui.Fg(ui.Green, "✓"))
		} else {
			fmt.Println("  The daemon isn't running.")
		}
	case "restart":
		if _, err := daemon.Stop(); err != nil {
			return err
		}
		return cmdDaemon([]string{"start"})
	case "status":
		if pid, ok := daemon.Running(); ok {
			fmt.Printf("  %s daemon running (pid %d) · log: %s\n", ui.Fg(ui.Green, "▌"), pid, daemon.LogPath())
		} else {
			fmt.Printf("  %s daemon not running · start it: fleetdeck daemon start\n", ui.Fg(ui.OffGray, "▌"))
		}
	case "log":
		b, err := os.ReadFile(daemon.LogPath())
		if err != nil {
			return fmt.Errorf("no daemon log yet")
		}
		fmt.Print(tailLines(string(b), 40))
	default:
		return usagef("unknown daemon command %q (start, stop, restart, status, log)", sub)
	}
	return nil
}

func runDaemon() error {
	stop := make(chan struct{})
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() { <-sig; close(stop) }()
	rec := &daemon.Recovery{}
	return daemon.Run(func() error { return daemonRound(rec) }, stop)
}

// daemonRound reloads the config and sessions each time, so changes made
// with other commands take effect without restarting the daemon.
func daemonRound(rec *daemon.Recovery) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	reg, err := fleet.LoadRegistry()
	if err != nil {
		return err
	}
	defer saveScanCache()
	for _, line := range rec.Check(cfg, reg, time.Now()) {
		daemon.Logf("%s", line)
	}
	if cfg.Hub == "" {
		return nil
	}
	rep, err := syncer.Round(&cfg, reg, Version, syncer.Options{Requests: true})
	if err != nil {
		return err
	}
	for _, r := range rep.Results {
		daemon.Logf("request %s from %s for %s: %s %s", r.Action, r.Sender(), r.Session, r.Result, r.Detail)
	}
	if rep.PublishedStatus || rep.PublishedBoard {
		daemon.Logf("synced: %d machines, %d sessions", rep.Machines, rep.Sessions)
	}
	return nil
}

func tailLines(s string, n int) string {
	count := 0
	for i := len(s) - 2; i >= 0; i-- {
		if s[i] == '\n' {
			count++
			if count == n {
				return s[i+1:]
			}
		}
	}
	return s
}

// ensureDaemon starts the daemon if this machine is set up and it isn't
// running, so opening the app or connecting Claude brings reporting back
// after a reboot or a WSL shutdown.
func ensureDaemon() {
	if cfg, err := config.Load(); err != nil || cfg.Hub == "" {
		return
	}
	daemon.Ensure(launch.Self())
}
