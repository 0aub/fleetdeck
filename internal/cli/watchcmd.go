package cli

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/0aub/fleetdeck/internal/actions"
	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/daemon"
	"github.com/0aub/fleetdeck/internal/fleet"
	"github.com/0aub/fleetdeck/internal/launch"
	"github.com/0aub/fleetdeck/internal/syncer"
	"github.com/0aub/fleetdeck/internal/ui"
)

// cmdWatch keeps the board on screen and redraws it every few seconds.
// It's the view to leave open in a corner of the screen.
func cmdWatch(args []string) error {
	_, opts, err := flags(args, "local")
	if err != nil {
		return err
	}
	every := 2 * time.Second
	if v := opts["every"]; v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < 500*time.Millisecond {
			return usagef("--every takes a duration of at least 500ms, like 5s")
		}
		every = d
	}
	local := opts["local"] != ""
	if !ui.IsTerminal(os.Stdout) {
		return statusView(os.Stdout, local, ui.Width())
	}

	out := os.Stdout
	fmt.Fprint(out, "\x1b[?1049h\x1b[?25l") // alternate screen, hide cursor
	restore := func() { fmt.Fprint(out, "\x1b[?25h\x1b[?1049l") }
	defer restore()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sig)

	keys, restoreKeys, haveKeys := ui.Keys(os.Stdin)
	defer restoreKeys()

	t := time.NewTicker(every)
	defer t.Stop()
	note := ""
	syncing := make(chan string, 1)
	for {
		var buf bytes.Buffer
		if err := statusView(&buf, local, ui.Width()); err != nil {
			fmt.Fprintln(&buf, ui.Fg(ui.Red, "  "+err.Error()))
		}
		watchFooter(&buf, every, haveKeys, note)
		draw(out, buf.String())
		select {
		case <-sig:
			return nil
		case <-t.C:
		case note = <-syncing:
		case k, open := <-keys:
			if !open {
				keys = nil
				continue
			}
			switch k {
			case 'q', 'Q':
				return nil
			case 's', 'S':
				if note == "syncing …" {
					continue
				}
				note = "syncing …"
				go func() { syncing <- quietSync() }()
			case 'd', 'D':
				note = "opening the dashboard in a new tab …"
				launch.OpenTab(mustConfig(), "dashboard", "", []string{launch.Self(), "dashboard"})
			}
		}
	}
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

// watchFooter shows the latest controller requests and whether the daemon
// is running.
func watchFooter(w io.Writer, every time.Duration, keys bool, note string) {
	now := time.Now()
	if rs := actions.RecentResults(); len(rs) > 0 {
		fmt.Fprintln(w, ui.Dim("  RECENT REQUESTS"))
		for i := len(rs) - 1; i >= 0 && i >= len(rs)-3; i-- {
			r := rs[i]
			mark := ui.Fg(ui.Green, "✓")
			if r.Result != "delivered" {
				mark = ui.Fg(ui.Red, "✗")
			}
			line := fmt.Sprintf("  %s %s %s → %s", mark, ui.Dim(ago(r.At, now)), r.Sender(), r.Session)
			if r.Detail != "" {
				line += ui.Dim(" · " + r.Detail)
			}
			fmt.Fprintln(w, ui.Truncate(line, ui.Width()-1))
		}
		fmt.Fprintln(w)
	}
	d := ui.Fg(ui.OffGray, "daemon off")
	if _, ok := daemon.Running(); ok {
		d = ui.Fg(ui.Green, "daemon on")
	}
	help := fmt.Sprintf("· refreshes every %s · Ctrl+C to quit", every)
	if keys {
		help = fmt.Sprintf("· every %s · s sync · d dashboard · q quit", every)
	}
	fmt.Fprintf(w, "  %s %s\n", d, ui.Fg(ui.Faint, help))
	if note != "" {
		fmt.Fprintln(w, "  "+ui.Dim(ui.Truncate(firstLine(note), ui.Width()-3)))
	}
}

// draw repaints the screen without clearing it first, so it doesn't flicker.
func draw(w io.Writer, frame string) {
	var b strings.Builder
	b.WriteString("\x1b[H")
	for _, l := range strings.Split(strings.TrimRight(frame, "\n"), "\n") {
		b.WriteString(l)
		b.WriteString("\x1b[K\r\n")
	}
	b.WriteString("\x1b[J")
	io.WriteString(w, b.String())
}
