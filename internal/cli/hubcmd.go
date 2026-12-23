package cli

import (
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/fleet"
	"github.com/0aub/fleetdeck/internal/hub"
	"github.com/0aub/fleetdeck/internal/syncer"
	"github.com/0aub/fleetdeck/internal/ui"
)

// cmdHub shows the hub, or connects one: `fleetdeck hub connect OWNER/REPO [--create]`.
func cmdHub(args []string) error {
	pos, opts, err := flags(args, "create")
	if err != nil {
		return err
	}
	if len(pos) == 0 {
		return hubInfo()
	}
	switch pos[0] {
	case "connect":
		if len(pos) != 2 {
			return usagef("usage: fleetdeck hub connect OWNER/REPO [--create]")
		}
		return hubConnect(pos[1], opts["create"] != "")
	default:
		return usagef("unknown hub command %q (try: fleetdeck hub connect OWNER/REPO)", pos[0])
	}
}

func hubInfo() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if cfg.Hub == "" {
		fmt.Println("  No hub yet. Create a private one with:")
		fmt.Println("    fleetdeck hub connect YOUR-GITHUB-NAME/fleet-hub --create")
		return nil
	}
	c := syncer.LoadCache()
	label := func(s string) string { return ui.Dim(ui.Pad(s, 14)) }
	fmt.Printf("  %s%s\n", label("hub"), cfg.Hub)
	fmt.Printf("  %s%s\n", label("this machine"), cfg.Machine)
	fmt.Printf("  %s%s\n", label("sharing"), cfg.Sharing)
	if c.Fetched.IsZero() {
		fmt.Printf("  %s%s\n", label("last sync"), ui.Dim("never (fleetdeck daemon start)"))
		return nil
	}
	fmt.Printf("  %s%s\n", label("last sync"), ago(c.Fetched, time.Now()))
	fmt.Println()
	for _, r := range c.Remotes {
		state := ui.Fg(ui.Green, "reporting")
		if r.Machine.Offline(time.Now()) {
			state = ui.Fg(ui.Red, "disconnected")
		}
		fmt.Printf("  %s %s %s %s\n", ui.Pad(r.Machine.Name, 14), ui.Pad(ui.Dim(r.Machine.OS), 8),
			ui.Pad(state, 10), ui.Dim(fmt.Sprintf("%d %s, last report %s", len(r.Sessions), plural(len(r.Sessions), "session", "sessions"), ago(r.Machine.Updated, time.Now()))))
	}
	return nil
}

func hubConnect(repo string, create bool) error {
	if !hub.HaveGit() {
		return fmt.Errorf("git is not installed; fleetdeck needs it to reach the hub")
	}
	if strings.HasPrefix(repo, "https://github.com/") {
		repo = strings.TrimSuffix(strings.TrimPrefix(repo, "https://github.com/"), ".git")
	}
	if create {
		gh, err := exec.LookPath("gh")
		if err != nil {
			return fmt.Errorf("--create needs the GitHub CLI (gh); or create a private repo on github.com and connect it without --create")
		}
		sp := ui.StartSpinner("creating the private repo " + repo + " …")
		out, err := exec.Command(gh, "repo", "create", repo, "--private",
			"--description", "fleetdeck hub: my Claude Code sessions, for my Claude chats").CombinedOutput()
		if err != nil && !strings.Contains(string(out), "already exists") {
			sp.Done(false, "couldn't create "+repo)
			return fmt.Errorf("gh: %s", strings.TrimSpace(string(out)))
		}
		sp.Done(true, "private repo "+repo)
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	cfg.Hub = repo
	// git does the cloning and pushing; when the GitHub CLI is signed in,
	// let git use that sign-in so the two never disagree
	gitUseGh()
	sp := ui.StartSpinner("connecting to the hub …")
	h := hub.New(repo, config.Dir())
	if err := h.Ensure(hub.Starter()); err != nil {
		sp.Done(false, "couldn't reach "+repo)
		return plainGitError(repo, err)
	}
	if err := cfg.Save(); err != nil {
		return err
	}
	sp.Done(true, "connected to "+repo)
	return runSync(&cfg)
}

func runSync(cfg *config.Config) error {
	reg, err := fleet.LoadRegistry()
	if err != nil {
		return err
	}
	sp := ui.StartSpinner("syncing with " + cfg.Hub + " …")
	rep, err := syncer.Round(cfg, reg, Version, syncer.Options{Requests: true})
	if err != nil {
		sp.Done(false, "sync failed")
		return err
	}
	what := "nothing new to publish"
	switch {
	case rep.PublishedStatus && rep.PublishedBoard:
		what = "published this machine and the board"
	case rep.PublishedStatus:
		what = "published this machine"
	case rep.PublishedBoard:
		what = "updated the board"
	}
	sp.Done(true, fmt.Sprintf("synced · %d %s · %d %s · %s", rep.Machines, plural(rep.Machines, "machine", "machines"),
		rep.Sessions, plural(rep.Sessions, "session", "sessions"), what))
	return nil
}

// gitUseGh makes git use the GitHub CLI's sign-in, when there is one.
func gitUseGh() {
	if gh := ghPath(); gh != "" && ghUser() != "" {
		_ = exec.Command(gh, "auth", "setup-git").Run()
	}
}

// plainGitError says in plain words why git couldn't reach the hub.
func plainGitError(repo string, err error) error {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "could not read Username"), strings.Contains(msg, "Authentication failed"),
		strings.Contains(msg, "terminal prompts disabled"):
		return fmt.Errorf("git on this machine isn't signed in to GitHub, so it can't open %s. Sign in with: gh auth login, then gh auth setup-git", repo)
	case strings.Contains(msg, "not found"), strings.Contains(msg, "Repository not found"):
		return fmt.Errorf("GitHub says %s doesn't exist for the account git uses here. Check the name, or sign in with the account that owns it: gh auth login", repo)
	}
	return err
}
