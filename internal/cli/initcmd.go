package cli

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/0aub/fleetdeck/internal/autostart"
	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/daemon"
	"github.com/0aub/fleetdeck/internal/fleet"
	"github.com/0aub/fleetdeck/internal/launch"
	"github.com/0aub/fleetdeck/internal/ui"
)

// cmdInit walks through the first setup on a machine: its name, what it
// shares, the hub, which sessions to manage, a controller, and autostart.
// Every step can be skipped and redone later with its own command.
func cmdInit(args []string) error {
	if !ui.IsTerminal(os.Stdin) {
		return fmt.Errorf("init asks questions, so run it in a terminal (or use the separate commands: fleetdeck help)")
	}
	in := bufio.NewReader(os.Stdin)
	ui.RevealBanner(os.Stdout, Version)
	fmt.Println()

	cfg, err := config.Load()
	if err != nil {
		return err
	}

	step(1, "This machine")
	for {
		name := strings.ToLower(ask(in, "Name on the board", cfg.Machine))
		if err := fleet.CheckName(name); err != nil {
			fmt.Println(ui.Fg(ui.Yellow, "    "+err.Error()))
			continue
		}
		cfg.Machine = name
		break
	}
	fmt.Println(ui.Dim("    full: your chats see session titles and latest replies"))
	fmt.Println(ui.Dim("    status: only names and states (for a work machine)"))
	for {
		v := ask(in, "Share full or status", cfg.Sharing)
		if v == config.ShareFull || v == config.ShareStatus {
			cfg.Sharing = v
			break
		}
		fmt.Println(ui.Fg(ui.Yellow, "    type full or status"))
	}
	if cfg.ClaudeBin == "" {
		// remember where claude is, for the daemon and autostart, which run without your shell's PATH
		if p, err := exec.LookPath("claude"); err == nil {
			cfg.ClaudeBin = p
		}
	}
	if err := cfg.Save(); err != nil {
		return err
	}

	step(2, "The hub (a private GitHub repo your chats read)")
	if cfg.Hub != "" {
		fmt.Printf("    connected to %s\n", ui.Bold(cfg.Hub))
	} else {
		_, haveGh := exec.LookPath("gh")
		hint := "OWNER/fleet-hub"
		if who := ghUser(); who != "" {
			hint = who + "/fleet-hub"
		}
		repo := ask(in, "Hub repo, or Enter to skip", hint)
		if repo != "" && repo != "skip" {
			create := haveGh == nil && isOwnerRepo(repo) && !repoExists(repo) &&
				yes(in, "Create "+repo+" as a private repo with gh", true)
			if err := hubConnect(repo, create); err != nil {
				fmt.Println(ui.Fg(ui.Red, "    "+err.Error()))
				fmt.Println(ui.Dim("    try again later: fleetdeck hub connect " + repo))
			}
		}
		cfg, _ = config.Load()
	}

	step(3, "Sessions to manage")
	st, err := loadState()
	if err != nil {
		return err
	}
	var candidates []fleet.Entry
	for _, e := range st.entries {
		if !e.Managed {
			candidates = append(candidates, e)
		}
	}
	if len(candidates) == 0 {
		fmt.Println(ui.Dim("    no recent sessions found; adopt one later: fleetdeck adopt SESSION"))
	} else {
		fmt.Println(ui.Dim("    managed sessions get a name, reopen after a crash, and can be steered by your chats"))
		fmt.Println(ui.Dim("    type a name to manage one, y to use the suggested name, or Enter to skip"))
		for _, e := range candidates {
			fmt.Printf("    %s %s %s\n", ui.Fg(ui.Hex(e.Color), ui.BarGlyph), ui.Truncate(e.Title, 50), ui.Dim("· "+e.Project+" · "+ago(e.LastActivity, st.now)))
			suggested := st.reg.SuggestName(e.Title, e.Project)
			name := ask(in, "  name "+ui.Dim("(y = "+suggested+")"), "")
			switch strings.ToLower(name) {
			case "", "-", "n", "no":
				continue
			case "y", "yes":
				name = suggested
			}
			if err := fleet.CheckName(name); err != nil {
				fmt.Println(ui.Fg(ui.Yellow, "      "+err.Error()+"; skipped"))
				continue
			}
			if err := st.reg.Add(fleet.Managed{Name: name, ID: e.ID, Cwd: e.Cwd}); err != nil {
				fmt.Println(ui.Fg(ui.Yellow, "      "+err.Error()+"; skipped"))
				continue
			}
			fmt.Printf("      %s %s\n", ui.Fg(ui.Green, "✓"), name)
		}
		if err := st.reg.Save(); err != nil {
			return err
		}
	}

	if cfg.Hub != "" {
		step(4, "A Claude chat to steer them")
		name := ask(in, "Controller name, or - to skip", "duet")
		if name != "" && name != "-" {
			scope := strings.Fields(ask(in, "Which sessions (* for all)", "*"))
			if err := controllerAdd(name, scope); err != nil {
				fmt.Println(ui.Fg(ui.Red, "    "+err.Error()))
			}
		}
	}

	step(5, "Start on sign-in")
	if env, err := autostart.Detect(); err == nil {
		p := autostart.PlanFor(env)
		if autostart.IsOn(p) {
			fmt.Println("    already on")
		} else if yes(in, "Reopen sessions and start the daemon when you sign in", true) {
			if err := cmdAutostart([]string{"on"}); err != nil {
				fmt.Println(ui.Fg(ui.Red, "    "+err.Error()))
			}
		}
	} else {
		fmt.Println(ui.Dim("    autostart isn't available here: " + err.Error()))
	}
	if pid, err := daemon.Start(launch.Self()); err == nil {
		fmt.Printf("    %s daemon running (pid %d)\n", ui.Fg(ui.Green, "✓"), pid)
	}

	fmt.Println()
	fmt.Println("  " + ui.Gradient("You're set.", ui.AccentA, ui.AccentB) + " Next:")
	fmt.Println("    fleetdeck watch      keep the board open")
	fmt.Println("    fleetdeck up         open your managed sessions")
	fmt.Println("    fleetdeck help       everything else")
	return nil
}

func step(n int, title string) {
	fmt.Printf("\n  %s %s\n", ui.Fg(ui.AccentA, fmt.Sprintf("%d/5", n)), ui.Bold(title))
}

// ask prints a question with a default and returns the answer (the default
// on Enter).
func ask(in *bufio.Reader, q, def string) string {
	if def != "" {
		fmt.Printf("    %s %s ", q, ui.Dim("["+def+"]"))
	} else {
		fmt.Printf("    %s: ", q)
	}
	line, err := in.ReadString('\n')
	line = strings.TrimSpace(line)
	if line == "" || err != nil && line == "" {
		return def
	}
	return line
}

func yes(in *bufio.Reader, q string, def bool) bool {
	d := "Y/n"
	if !def {
		d = "y/N"
	}
	for {
		switch strings.ToLower(ask(in, q, d)) {
		case d, "":
			return def
		case "y", "yes":
			return true
		case "n", "no":
			return false
		}
		fmt.Println(ui.Fg(ui.Yellow, "    type y or n"))
	}
}

// isOwnerRepo reports whether s looks like a GitHub OWNER/REPO.
func isOwnerRepo(s string) bool {
	owner, repo, ok := strings.Cut(s, "/")
	return ok && owner != "" && repo != "" && !strings.ContainsAny(s, ":\\ ") &&
		!strings.Contains(repo, "/") && !strings.HasPrefix(s, ".")
}

// repoExists asks gh whether the repo is already there.
func repoExists(repo string) bool {
	gh, err := exec.LookPath("gh")
	if err != nil {
		return false
	}
	return exec.Command(gh, "repo", "view", repo, "--json", "name").Run() == nil
}

// ghUser is the signed-in GitHub CLI user, or "".
func ghUser() string {
	gh, err := exec.LookPath("gh")
	if err != nil {
		return ""
	}
	out, err := exec.Command(gh, "api", "user", "--jq", ".login").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
