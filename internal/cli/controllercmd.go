package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/deliver"
	"github.com/0aub/fleetdeck/internal/engines"
	"github.com/0aub/fleetdeck/internal/fleet"
	"github.com/0aub/fleetdeck/internal/hub"
	"github.com/0aub/fleetdeck/internal/launch"
	"github.com/0aub/fleetdeck/internal/syncer"
	"github.com/0aub/fleetdeck/internal/ui"
)

func openHub() (config.Config, *hub.Hub, error) {
	cfg, err := config.Load()
	if err != nil {
		return cfg, nil, err
	}
	if cfg.Hub == "" {
		return cfg, nil, fmt.Errorf("no hub yet (run `fleetdeck hub connect OWNER/REPO --create`)")
	}
	h := hub.New(cfg.Hub, config.Dir())
	if err := h.Ensure(hub.Starter()); err != nil {
		return cfg, nil, err
	}
	return cfg, h, nil
}

// cmdController manages the Claude chats allowed to steer sessions.
func cmdController(args []string) error {
	if len(args) == 0 || args[0] == "list" {
		return controllerList()
	}
	switch args[0] {
	case "add":
		if len(args) < 2 {
			return usagef(`usage: fleetdeck controller add NAME [SCOPE...]   (SCOPE: "*", "web-*", "project:web", "!name")`)
		}
		scope := args[2:]
		if len(scope) == 0 {
			scope = []string{"*"}
		}
		return controllerAdd(args[1], scope)
	case "rm", "remove":
		if len(args) != 2 {
			return usagef("usage: fleetdeck controller rm NAME")
		}
		return controllerRemove(args[1])
	case "prompt":
		if len(args) != 2 {
			return usagef("usage: fleetdeck controller prompt NAME")
		}
		cfg, h, err := openHub()
		if err != nil {
			return err
		}
		ctl, err := hub.LoadControllers(h.Dir)
		if err != nil {
			return err
		}
		c, ok := ctl.Controllers[args[1]]
		if !ok {
			return fmt.Errorf("no controller named %q", args[1])
		}
		showPrompt(cfg, args[1], c.Scope)
		return nil
	default:
		return usagef("unknown controller command %q (add, rm, list, prompt)", args[0])
	}
}

func controllerList() error {
	_, h, err := openHub()
	if err != nil {
		return err
	}
	if err := h.Pull(); err != nil {
		return err
	}
	ctl, err := hub.LoadControllers(h.Dir)
	if err != nil {
		return err
	}
	if len(ctl.Controllers) == 0 {
		fmt.Println(`  No controllers yet. Let a Claude chat steer everything: fleetdeck controller add duet "*"`)
		return nil
	}
	for _, n := range ctl.Names() {
		fmt.Printf("  %s %s\n", ui.Pad(ui.Bold(n), 24), ui.Dim(strings.Join(ctl.Controllers[n].Scope, " ")))
	}
	return nil
}

func controllerAdd(name string, scope []string) error {
	if err := hub.CheckControllerName(name); err != nil {
		return usagef("%s", err)
	}
	for _, p := range scope {
		if err := hub.CheckScope(p); err != nil {
			return usagef("%s", err)
		}
	}
	cfg, h, err := openHub()
	if err != nil {
		return err
	}
	err = h.Commit("Add controller "+name, func(dir string) error {
		ctl, err := hub.LoadControllers(dir)
		if err != nil {
			return err
		}
		ctl.Controllers[name] = hub.Controller{Scope: scope, Added: time.Now().UTC()}
		return ctl.Save(dir)
	})
	if err != nil {
		return err
	}
	fmt.Printf("  %s controller %s can reach: %s\n\n", ui.Fg(ui.Green, "✓"), ui.Bold(name), strings.Join(scope, " "))
	fmt.Println("  Use it from the Claude desktop app: fleetdeck connect desktop --as " + name)
	fmt.Println(ui.Dim("  For a chat that can write to GitHub instead: fleetdeck controller prompt " + name))
	_ = cfg
	return nil
}

func controllerRemove(name string) error {
	_, h, err := openHub()
	if err != nil {
		return err
	}
	found := false
	err = h.Commit("Remove controller "+name, func(dir string) error {
		ctl, err := hub.LoadControllers(dir)
		if err != nil {
			return err
		}
		_, found = ctl.Controllers[name]
		delete(ctl.Controllers, name)
		return ctl.Save(dir)
	})
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("no controller named %q", name)
	}
	fmt.Printf("  %s %s can no longer send requests\n", ui.Fg(ui.Green, "✓"), name)
	return nil
}

// ControllerPrompt is the message to paste into a personal agent or chat
// (Claude, Meta Muse, ChatGPT, Antigravity, etc.) to make it a controller.
func ControllerPrompt(repo, name string, scope []string) string {
	return fmt.Sprintf("You can see and steer my coding sessions (Claude Code, Codex, and Antigravity) through the private GitHub repository %s. "+
		"Read CONTROLLER.md and STATUS.md on its main branch and follow CONTROLLER.md exactly. Your controller name is %q and your scope is: %s. "+
		"Start by reading STATUS.md (or board.md on the board branch) and tell me which sessions need me.",
		repo, name, strings.Join(scope, " "))
}

func showPrompt(cfg config.Config, name string, scope []string) {
	text := ControllerPrompt(cfg.Hub, name, scope)
	fmt.Println("  Paste this into the Claude chat:")
	width := min(ui.Width()-6, 72)
	if width < 30 {
		width = 30
	}
	fmt.Println("  ┌" + strings.Repeat("─", width+2) + "┐")
	for _, l := range wrap(text, width) {
		fmt.Println("  │ " + ui.Pad(l, width) + " │")
	}
	fmt.Println("  └" + strings.Repeat("─", width+2) + "┘")
	if copyToClipboard(text) {
		fmt.Println(ui.Dim("  (copied to the clipboard)"))
	}
	fmt.Println(ui.Dim("  The chat needs a GitHub tool that can create files in " + cfg.Hub + "."))
	fmt.Println(ui.Dim("  Claude's built-in GitHub connector only reads: with it the chat sees the board but can't steer."))
	fmt.Println(ui.Dim("  For the Claude desktop app or Claude Code, use instead: fleetdeck connect desktop --as " + name))
}

func wrap(s string, width int) []string {
	var lines []string
	line := ""
	var words []string
	for _, w := range strings.Fields(s) {
		// a word longer than a line (a URL, a path) is split
		for r := []rune(w); ; r = r[width:] {
			if len(r) <= width {
				words = append(words, string(r))
				break
			}
			words = append(words, string(r[:width]))
		}
	}
	for _, w := range words {
		if line != "" && len([]rune(line))+1+len([]rune(w)) > width {
			lines = append(lines, line)
			line = w
			continue
		}
		if line == "" {
			line = w
		} else {
			line += " " + w
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}

// copyToClipboard tries the platform's clipboard tool; it reports success.
func copyToClipboard(text string) bool {
	var candidates [][]string
	switch {
	case runtime.GOOS == "windows":
		candidates = [][]string{{"clip.exe"}}
	case runtime.GOOS == "darwin":
		candidates = [][]string{{"pbcopy"}}
	case launch.IsWSL():
		candidates = [][]string{{"clip.exe"}, {"/mnt/c/Windows/System32/clip.exe"}}
	default:
		candidates = [][]string{{"wl-copy"}, {"xclip", "-selection", "clipboard"}, {"xsel", "--clipboard", "--input"}}
	}
	for _, c := range candidates {
		if _, err := exec.LookPath(c[0]); err != nil {
			if _, err := os.Stat(c[0]); err != nil {
				continue
			}
		}
		cmd := exec.Command(c[0], c[1:]...)
		cmd.Stdin = strings.NewReader(text)
		if cmd.Run() == nil {
			return true
		}
	}
	return false
}

// cmdSend messages a session: directly when it runs on this machine,
// through the hub when it runs on another.
func cmdSend(args []string) error {
	if len(args) < 2 {
		return usagef(`usage: fleetdeck send SESSION "message"`)
	}
	return sendTo(args[0], hub.ActMessage, strings.Join(args[1:], " "))
}

func cmdNudge(args []string) error {
	if len(args) != 1 {
		return usagef("usage: fleetdeck nudge SESSION")
	}
	return sendTo(args[0], hub.ActNudge, "")
}

func sendTo(ref, action, text string) error {
	st, err := loadState()
	if err != nil {
		return err
	}
	if e, ok := fleet.Find(st.entries, ref); ok {
		if text == "" {
			text = hub.NudgeText
		}
		wrapped := deliver.Wrap("you, from "+st.cfg.Machine, text)
		if engines.IsTurnBased(e.EngineName()) {
			m, managed := st.reg.ByID(e.ID)
			if !managed {
				return fmt.Errorf("adopt %s first so fleetdeck can run %s turns on it: fleetdeck adopt %s", e.Name, engines.Label(e.Engine), e.Name)
			}
			busy := engines.ActiveTurnPID(m.Name) > 0
			if m.Paused || !m.Started {
				m.Paused = false
				m.Started = true
				_ = st.reg.Save()
			}
			if err := engines.CheckBinary(st.cfg, m.EngineName()); err != nil {
				return err
			}
			if err := engines.EnqueueTurn(launch.Self(), m.Name, engines.TurnItem{
				From:     "fleetdeck@" + st.cfg.Machine,
				By:       "you, from " + st.cfg.Machine,
				Text:     text,
				Wrapped:  wrapped,
				ReportTo: m.Parent,
				At:       time.Now().UTC(),
			}); err != nil {
				return err
			}
			if busy {
				fmt.Printf("  %s queued for %s (%s is finishing its current turn)\n", ui.Fg(ui.Green, "✓"), e.Name, engines.Label(m.Engine))
			} else {
				fmt.Printf("  %s started %s turn on %s\n", ui.Fg(ui.Green, "✓"), engines.Label(m.Engine), e.Name)
			}
			return nil
		}
		if e.State == fleet.Stopped {
			m, managed := st.reg.ByID(e.ID)
			if !managed {
				return fmt.Errorf("%s is not running", e.Name)
			}
			if err := launch.Start(st.cfg, launchSession(m, e), wrapped); err != nil {
				return err
			}
			fmt.Printf("  %s %s was stopped; started it with your message\n", ui.Fg(ui.Green, "✓"), e.Name)
			return nil
		}
		sp := ui.StartSpinner("delivering to " + e.Name + " …")
		name := e.Name
		if !e.Managed && e.Title != "" {
			name = e.Title
		}
		if err := deliver.Send(deliver.Target{Name: name, ID: e.ID, Cwd: e.Cwd}, wrapped,
			deliver.Options{ClaudeBin: launch.ClaudeBin(st.cfg), Model: st.cfg.RelayModel}); err != nil {
			sp.Done(false, "not delivered")
			return err
		}
		sp.Done(true, "delivered to "+e.Name)
		return nil
	}
	// not on this machine: send it through the hub
	all := syncer.Merge(nil, st.cfg.Machine, syncer.LoadCache())
	e, ok := fleet.Find(all, ref)
	if !ok {
		return fmt.Errorf("no session %q on any machine (see `fleetdeck status`)", ref)
	}
	if err := queueRequest(e.Name, "fleetdeck@"+st.cfg.Machine, action, text); err != nil {
		return err
	}
	fmt.Printf("  %s sent to %s on %s through the hub; it arrives within a minute\n", ui.Fg(ui.Green, "✓"), e.Name, e.Machine)
	return nil
}

// queueRequest adds a request for a session on another machine to the hub.
// That machine checks the controller's scope and carries it out on its
// next sync.
func queueRequest(session, from, action, text string) error {
	return queueRequestBy(session, from, "", action, text)
}

// queueRequestBy is queueRequest with the sender's own description.
func queueRequestBy(session, from, by, action, text string) error {
	_, h, err := openHub()
	if err != nil {
		return err
	}
	path := hub.NewRequestPath(session, action, time.Now())
	return h.Commit("Request for "+session+" from "+from, func(dir string) error {
		full := filepath.Join(dir, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return err
		}
		return os.WriteFile(full, []byte(hub.RequestContentBy(from, by, action, text)), 0o644)
	})
}
