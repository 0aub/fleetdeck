package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"github.com/0aub/fleetdeck/internal/note"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/daemon"
	"github.com/0aub/fleetdeck/internal/engines"
	"github.com/0aub/fleetdeck/internal/fleet"
	"github.com/0aub/fleetdeck/internal/launch"
	"github.com/0aub/fleetdeck/internal/ui"
)

// managedEntry finds a managed session on this machine by name.
func (st *state) managedEntry(name string) (*fleet.Managed, fleet.Entry, error) {
	m, ok := st.reg.ByName(name)
	if !ok {
		return nil, fleet.Entry{}, fmt.Errorf("no managed session named %q on this machine (adopt it first)", name)
	}
	e, _ := fleet.Find(st.entries, m.ID)
	return m, e, nil
}

func launchSession(m *fleet.Managed, e fleet.Entry) launch.Session {
	return launch.Session{
		Name: m.Name, ID: m.ID, Cwd: m.Cwd, Color: e.Color,
		Parent: m.Parent, Engine: m.EngineName(), Sandbox: m.Sandbox,
	}
}

func cmdStart(args []string) error {
	if len(args) != 1 {
		return usagef("usage: fleetdeck start NAME")
	}
	st, err := loadState()
	if err != nil {
		return err
	}
	m, e, err := st.managedEntry(args[0])
	if err != nil {
		return err
	}
	if err := launch.Start(st.cfg, launchSession(m, e), ""); errors.Is(err, launch.ErrRunning) {
		fmt.Printf("  %s %s is already running\n", ui.Dim("·"), m.Name)
	} else if err != nil {
		return err
	} else {
		fmt.Printf("  %s started %s\n", ui.Fg(ui.Green, "✓"), ui.Bold(m.Name))
	}
	changed := false
	if m.Paused {
		m.Paused = false
		changed = true
	}
	if engines.IsTurnBased(m.Engine) && !m.Started {
		m.Started = true
		changed = true
	}
	if changed {
		return st.reg.Save()
	}
	return nil
}

func cmdStop(args []string) error {
	if len(args) != 1 {
		return usagef("usage: fleetdeck stop NAME")
	}
	st, err := loadState()
	if err != nil {
		return err
	}
	m, e, err := st.managedEntry(args[0])
	if err != nil {
		return err
	}
	if err := launch.Stop(st.cfg, launchSession(m, e)); err != nil {
		return err
	}
	m.Paused = true
	if err := st.reg.Save(); err != nil {
		return err
	}
	fmt.Printf("  %s stopped %s %s\n", ui.Fg(ui.Green, "✓"), ui.Bold(m.Name), ui.Dim("(paused: `up` leaves it alone until you start it)"))
	return nil
}

func cmdRestart(args []string) error {
	if len(args) != 1 {
		return usagef("usage: fleetdeck restart NAME")
	}
	st, err := loadState()
	if err != nil {
		return err
	}
	m, e, err := st.managedEntry(args[0])
	if err != nil {
		return err
	}
	sp := ui.StartSpinner("restarting " + m.Name + " …")
	if err := launch.Restart(st.cfg, launchSession(m, e), st.cfg.RestoreMessage); err != nil {
		sp.Done(false, "couldn't restart "+m.Name)
		return err
	}
	sp.Done(true, "restarted "+m.Name)
	if m.Paused || (engines.IsTurnBased(m.Engine) && !m.Started) {
		m.Paused = false
		if engines.IsTurnBased(m.Engine) {
			m.Started = true
		}
		return st.reg.Save()
	}
	return nil
}

// cmdUp opens every managed session that isn't running, except paused
// ones. It is the command to run after a crash or a reboot.
func cmdUp(args []string) error {
	_, opts, err := flags(args, "quiet")
	if err != nil {
		return err
	}
	quiet := opts["quiet"] != ""
	st, err := loadState()
	if err != nil {
		return err
	}
	if len(st.reg.Sessions) == 0 {
		if !quiet {
			fmt.Println("  No managed sessions yet. Adopt one: fleetdeck adopt NAME")
		}
		return nil
	}
	if needsOpening(st) {
		updateClaude(st.cfg, quiet)
	}
	opened := 0
	regChanged := false
	for i := range st.reg.Sessions {
		m := &st.reg.Sessions[i]
		e, _ := fleet.Find(st.entries, m.ID)
		switch {
		case m.Paused:
			if !quiet {
				fmt.Printf("  %s %s %s\n", ui.Dim("·"), ui.Pad(m.Name, 26), ui.Dim("paused"))
			}
		case engines.IsTurnBased(m.Engine):
			if err := launch.Start(st.cfg, launchSession(m, e), ""); err != nil {
				fmt.Printf("  %s %s %s\n", ui.Fg(ui.Red, "✗"), ui.Pad(m.Name, 26), err)
				continue
			}
			if !m.Started {
				m.Started = true
				regChanged = true
			}
			if !quiet {
				fmt.Printf("  %s %s %s\n", ui.Fg(ui.Green, "✓"), ui.Pad(m.Name, 26), ui.Dim("ready ("+m.EngineName()+")"))
			}
		case launch.Running(m.ID):
			if !quiet {
				fmt.Printf("  %s %s %s\n", ui.Fg(ui.Green, "✓"), ui.Pad(m.Name, 26), ui.Dim("running"))
			}
		default:
			if opened > 0 {
				time.Sleep(1500 * time.Millisecond) // let the terminal window settle between tabs
			}
			if err := launch.Start(st.cfg, launchSession(m, e), st.cfg.RestoreMessage); err != nil && !errors.Is(err, launch.ErrRunning) {
				fmt.Printf("  %s %s %s\n", ui.Fg(ui.Red, "✗"), ui.Pad(m.Name, 26), err)
				continue
			}
			opened++
			fmt.Printf("  %s %s %s\n", ui.Fg(ui.AccentA, "↑"), ui.Pad(m.Name, 26), "opened")
		}
	}
	if regChanged {
		_ = st.reg.Save()
	}
	pid, err := daemon.Start(launch.Self())
	if err != nil {
		fmt.Printf("  %s %s %s\n", ui.Fg(ui.Red, "✗"), ui.Pad("daemon", 26), err)
	} else if !quiet {
		fmt.Printf("  %s %s %s\n", ui.Fg(ui.Green, "✓"), ui.Pad("daemon", 26), ui.Dim(fmt.Sprintf("running (pid %d)", pid)))
	}
	return nil
}

// cmdRunSession runs inside a session's tab: it starts claude with the
// session's flags and keeps the tab open with a message if claude exits by
// itself.
func cmdRunSession(args []string) error {
	if len(args) != 1 {
		return usagef("usage: fleetdeck run-session NAME")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	reg, err := fleet.LoadRegistry()
	if err != nil {
		return err
	}
	m, ok := reg.ByName(args[0])
	if !ok {
		return holdOpen(fmt.Errorf("no managed session named %q", args[0]))
	}
	fmt.Printf("\x1b]0;%s\x07", m.Name)
	if launch.Running(m.ID) {
		return holdOpen(fmt.Errorf("%s is already open somewhere else (another tab or an editor); close that one first", m.Name))
	}
	if err := launch.CheckClaude(cfg); err != nil {
		return holdOpen(fmt.Errorf("%w. Then run `fleetdeck start %s`", err, m.Name))
	}
	s := launch.Session{Name: m.Name, ID: m.ID, Cwd: m.Cwd}
	prompt := launch.TakePrompt(m.ID)
	note.Prepare(m.Cwd)
	var limiter daemon.Limiter
	for {
		cmd := exec.Command(launch.ClaudeBin(cfg), launch.SessionArgs(cfg, s, prompt)...)
		if st, err := os.Stat(m.Cwd); err == nil && st.IsDir() {
			cmd.Dir = m.Cwd
		}
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		fmt.Println(ui.Dim("fleetdeck · " + m.Name + " · " + cmd.Dir))
		runErr := cmd.Run()
		if launch.TakeClosing(m.ID) {
			return nil // stopped on purpose: close quietly
		}
		if runErr == nil {
			// a normal exit (/exit): the user chose to leave
			return holdOpen(nil)
		}
		fmt.Println(ui.Fg(ui.Red, "claude exited: "+runErr.Error()))
		if !limiter.Allow(m.ID, time.Now()) {
			return holdOpen(fmt.Errorf("it crashed %d times within an hour, so it stays down. Run `fleetdeck start %s` when it's fixed", daemon.MaxRestarts, m.Name))
		}
		fmt.Println(ui.Dim("restarting in 5 seconds (Ctrl+C to stop)"))
		time.Sleep(5 * time.Second)
		prompt = cfg.RestoreMessage
	}
}

// holdOpen shows err and waits for Enter, so a tab doesn't vanish before
// you can read what happened.
func holdOpen(err error) error {
	if err != nil {
		fmt.Println(ui.Fg(ui.Red, "fleetdeck: "+err.Error()))
	}
	fmt.Print(ui.Dim("Press Enter to close this tab."))
	bufio.NewReader(os.Stdin).ReadString('\n')
	return nil
}

func needsOpening(st *state) bool {
	for _, m := range st.reg.Sessions {
		if !engines.IsTurnBased(m.Engine) && !m.Paused && !launch.Running(m.ID) {
			return true
		}
	}
	return false
}

// updateClaude runs `claude update` before sessions open, at most every 12
// hours, so a session never starts on an old Claude Code.
func updateClaude(cfg config.Config, quiet bool) {
	if cfg.SkipClaudeUpdate {
		return
	}
	stamp := filepath.Join(config.Dir(), "claude-updated")
	if st, err := os.Stat(stamp); err == nil && time.Since(st.ModTime()) < 12*time.Hour {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var sp *ui.Spinner
	if !quiet {
		sp = ui.StartSpinner("checking for a Claude Code update …")
	}
	out, err := exec.CommandContext(ctx, launch.ClaudeBin(cfg), "update").CombinedOutput()
	if err != nil {
		if sp != nil {
			sp.Done(false, "claude update failed (sessions open anyway)")
		}
		return
	}
	os.MkdirAll(config.Dir(), 0o755)
	os.WriteFile(stamp, nil, 0o644)
	if sp != nil {
		msg := "Claude Code is up to date"
		if s := string(out); strings.Contains(strings.ToLower(s), "updated") || strings.Contains(strings.ToLower(s), "successfully") {
			msg = "Claude Code updated"
		}
		sp.Done(true, msg)
	}
}
