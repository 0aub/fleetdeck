package cli

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/0aub/fleetdeck/internal/autostart"
	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/connect"
	"github.com/0aub/fleetdeck/internal/daemon"
	"github.com/0aub/fleetdeck/internal/engines"
	"github.com/0aub/fleetdeck/internal/fleet"
	"github.com/0aub/fleetdeck/internal/launch"
	"github.com/0aub/fleetdeck/internal/ui"
)

// cmdInit walks through the first setup on a machine: its name, what it
// shares, the hub, which sessions to manage, a controller, and autostart.
// Every step can be skipped and redone later with its own command.
func cmdInit(args []string) error {
	_, opts, err := flags(args)
	if err != nil {
		return err
	}
	join := opts["join"]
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
	if genericHostname(cfg.Machine) {
		if u := userName(); u != "" {
			cfg.Machine = u
		}
	}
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
	if cfg.ClaudeBin != "" {
		if _, err := os.Stat(cfg.ClaudeBin); err != nil {
			cfg.ClaudeBin = "" // it moved (reinstalled); find it again below
		}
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
	if err := launch.CheckClaude(cfg); err != nil {
		fmt.Println(ui.Fg(ui.Yellow, "    "+err.Error()))
		fmt.Println(ui.Dim("    setup goes on; sessions won't open until Claude Code is fixed. Check with fleetdeck doctor"))
	}

	step(2, "The hub (a private GitHub repo that joins your machines)")
	if cfg.Hub != "" {
		fmt.Printf("    connected to %s\n", ui.Bold(cfg.Hub))
	} else {
		hubStep(in, join)
		cfg, _ = config.Load()
	}

	step(3, "Sessions to manage")
	st, err := loadState()
	if err != nil {
		return err
	}
	var candidates []fleet.Entry
	for _, e := range st.entries {
		if !e.Managed && e.State != fleet.Offline {
			candidates = append(candidates, e)
		}
	}
	const maxList = 15
	if len(candidates) > maxList {
		candidates = candidates[:maxList]
	}
	if len(candidates) == 0 {
		fmt.Println(ui.Dim("    no recent sessions found; adopt one later: fleetdeck adopt SESSION"))
	} else {
		fmt.Println(ui.Dim("    managed sessions keep a name, reopen after a crash, and can be steered by your chats"))
		var def []string
		names := map[int]string{}
		for i, e := range candidates {
			names[i] = st.reg.SuggestName(e.Title, e.Project)
			mark := ""
			if e.Renamed {
				mark = ui.Fg(ui.Green, " · named by you")
				def = append(def, fmt.Sprint(i+1))
			}
			fmt.Printf("    %s %s %s%s\n", ui.Dim(fmt.Sprintf("%2d", i+1)), ui.Fg(ui.Hex(e.Color), ui.BarGlyph),
				ui.Pad(ui.Truncate(names[i], 32), 32), ui.Dim(" "+e.Project+" · "+ago(e.LastActivity, st.now))+mark)
		}
		defText := "none"
		if len(def) > 0 {
			defText = strings.Join(def, " ")
		}
		var picks []int
		for {
			answer := strings.ToLower(ask(in, "Which to manage? numbers, all, or none", defText))
			var err error
			picks, err = parsePicks(answer, len(candidates))
			if err == nil {
				break
			}
			fmt.Println(ui.Fg(ui.Yellow, "    "+err.Error()))
		}
		for _, i := range picks {
			e := candidates[i]
			name := st.reg.SuggestName(e.Title, e.Project)
			eng := ""
			if e.Engine != "" && e.Engine != engines.EngineClaude {
				eng = e.Engine
			}
			if err := st.reg.Add(fleet.Managed{Name: name, ID: e.ID, Cwd: e.Cwd, Engine: eng, Started: engines.IsTurnBased(eng)}); err != nil {
				fmt.Println(ui.Fg(ui.Yellow, "      "+name+": "+err.Error()))
				continue
			}
			fmt.Printf("      %s %s\n", ui.Fg(ui.Green, "✓"), name)
		}
		if err := st.reg.Save(); err != nil {
			return err
		}
		if len(picks) > 0 {
			fmt.Println(ui.Dim("    rename one later: fleetdeck rm NAME, then fleetdeck adopt SESSION --name NEW"))
		}
	}

	step(4, "Let Claude chats see and steer them")
	if paths, err := connect.DesktopConfigs(); err != nil {
		fmt.Println(ui.Dim("    " + err.Error() + "; later: fleetdeck connect desktop"))
	} else if connect.IsConnected(paths[0]) {
		fmt.Println("    the Claude desktop app is already connected")
		if err := linkFolder(in, ""); err != nil {
			fmt.Println(ui.Fg(ui.Red, "    "+err.Error()))
		}
	} else if yes(in, "Add fleetdeck to the Claude desktop app", true) {
		if err := connectDesktop("", in, ""); err != nil {
			fmt.Println(ui.Fg(ui.Red, "    "+err.Error()))
		}
	}

	if connect.ClaudeCodeConnected() {
		fmt.Println("    Claude Code is already connected")
	} else if yes(in, "Add fleetdeck to Claude Code, so leads and workers can message each other", true) {
		if err := connect.ClaudeCode(launch.ClaudeBin(cfg), ""); err != nil {
			fmt.Println(ui.Fg(ui.Red, "    "+err.Error()))
		} else {
			fmt.Printf("    %s added to Claude Code\n", ui.Fg(ui.Green, "✓"))
		}
	}

	if _, _, hasAgy := engines.Installed(cfg, engines.EngineAgy); hasAgy {
		if connect.AntigravityConnected() {
			fmt.Println("    Antigravity CLI is already connected")
		} else if yes(in, "Add fleetdeck to Antigravity CLI (agy)", true) {
			if _, err := connect.Antigravity(connect.AntigravityConfigPath(), connect.LocalEntryFor("")); err != nil {
				fmt.Println(ui.Fg(ui.Red, "    "+err.Error()))
			} else {
				fmt.Printf("    %s added to Antigravity CLI\n", ui.Fg(ui.Green, "✓"))
			}
		}
	}
	if _, _, hasCodex := engines.Installed(cfg, engines.EngineCodex); hasCodex {
		if connect.CodexConnected(connect.CodexConfigPath()) {
			fmt.Println("    Codex CLI is already connected")
		} else if yes(in, "Add fleetdeck to Codex CLI", true) {
			if _, err := connect.Codex(connect.CodexConfigPath(), connect.LocalEntryFor("")); err != nil {
				fmt.Println(ui.Fg(ui.Red, "    "+err.Error()))
			} else {
				fmt.Printf("    %s added to Codex CLI\n", ui.Fg(ui.Green, "✓"))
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
	if cfg, _ := config.Load(); cfg.Hub == "" {
		fmt.Println("  " + ui.Fg(ui.Yellow, "Set up, but not connected to a hub:") + " this machine works on its own and")
		fmt.Println("  your other machines and Claude chats can't see it. Connect it with:")
		fmt.Println("    " + ui.Bold("fleetdeck hub connect OWNER/REPO"))
		return nil
	}
	fmt.Println("  " + ui.Gradient("You're set.", ui.AccentA, ui.AccentB) + " Next:")
	fmt.Println("    fleetdeck            open the app")
	fmt.Println("    fleetdeck up         open your managed sessions")
	fmt.Println("    fleetdeck help       everything else")
	if cfg.Hub != "" {
		fmt.Println()
		fmt.Println("  To add another machine, install fleetdeck there and run:")
		fmt.Println("    " + ui.Bold("fleetdeck init --join "+cfg.Hub))
	}
	return nil
}

// hubStep connects this machine to a hub: an existing one (another machine
// made it) or a new one. It says plainly what GitHub sign-in this machine
// has and fixes a missing one on the spot.
func hubStep(in *bufio.Reader, join string) {
	gh := ghPath()
	fmt.Println(ui.Dim("    " + gitHubStatus(gh)))
	choice := "1"
	if join == "" {
		fmt.Println("    1  join the hub you made on another machine")
		fmt.Println("    2  make a new hub (this is your first machine)")
		fmt.Println("    3  skip for now")
		for {
			choice = ask(in, "Choose", "1")
			if choice == "1" || choice == "2" || choice == "3" {
				break
			}
			fmt.Println(ui.Fg(ui.Yellow, "    type 1, 2 or 3"))
		}
	}
	if choice == "3" {
		fmt.Println(ui.Dim("    later: fleetdeck hub connect OWNER/REPO"))
		return
	}
	repo := join
	for repo == "" || !isOwnerRepo(repo) {
		if repo != "" {
			fmt.Println(ui.Fg(ui.Yellow, "    type it as OWNER/REPO, like your-github-name/fleet-hub"))
		}
		repo = ask(in, "Hub repo (OWNER/REPO, - to skip)", hubHint())
		if repo == "-" {
			fmt.Println(ui.Dim("    later: fleetdeck hub connect OWNER/REPO"))
			return
		}
		repo = strings.TrimSuffix(strings.TrimPrefix(repo, "https://github.com/"), ".git")
	}

	if choice == "2" {
		if gh == "" {
			fmt.Println(ui.Fg(ui.Yellow, "    making a hub needs the GitHub CLI: https://cli.github.com"))
			fmt.Println(ui.Dim("    or create a private repo named " + repo + " on github.com, then: fleetdeck hub connect " + repo))
			return
		}
		if ghUser() == "" && !signIn(in, gh, repo) {
			return
		}
		if repoExists(repo) {
			fmt.Println(ui.Dim("    " + repo + " already exists, so this machine joins it"))
			choice = "1"
		}
	}
	if choice == "1" && !repoExists(repo) {
		fmt.Println(ui.Fg(ui.Yellow, "    this machine can't open "+repo))
		if who := ghUser(); who != "" {
			fmt.Println(ui.Dim("    GitHub is signed in here as " + who + ", which can't see it. Check the name, or sign in with the account that owns it"))
		} else {
			fmt.Println(ui.Dim("    GitHub isn't signed in here, or the name is wrong"))
		}
		if gh == "" || !signIn(in, gh, repo) {
			fmt.Println(ui.Dim("    when GitHub is signed in here: fleetdeck hub connect " + repo))
			return
		}
		if !repoExists(repo) {
			fmt.Println(ui.Fg(ui.Yellow, "    still can't open "+repo+"; check the name and that this account can see it"))
			fmt.Println(ui.Dim("    then: fleetdeck hub connect " + repo))
			return
		}
	}
	for {
		err := hubConnect(repo, choice == "2")
		if err == nil {
			return
		}
		fmt.Println(ui.Fg(ui.Red, "    "+err.Error()))
		if gh := ghPath(); gh != "" && signIn(in, gh, repo) {
			continue
		}
		fmt.Println(ui.Dim("    try again later: fleetdeck hub connect " + repo))
		return
	}
}

func ghPath() string {
	p, err := exec.LookPath("gh")
	if err != nil {
		return ""
	}
	return p
}

// gitHubStatus is one line on how this machine reaches GitHub.
func gitHubStatus(gh string) string {
	switch {
	case gh == "":
		return "GitHub CLI: not installed (git's saved sign-in is used)"
	case ghUser() == "":
		return "GitHub CLI: not signed in"
	default:
		return "GitHub CLI: signed in as " + ghUser()
	}
}

// hubHint suggests a hub name from this machine's own GitHub account.
func hubHint() string {
	if who := guessGitHubUser(); who != "" {
		return who + "/fleet-hub"
	}
	return ""
}

// signIn runs the GitHub CLI's own sign-in, then lets git use it.
func signIn(in *bufio.Reader, gh, repo string) bool {
	if !yes(in, "Sign in to GitHub now (opens your browser), with the account that owns "+repo, true) {
		return false
	}
	cmd := exec.Command(gh, "auth", "login", "--hostname", "github.com", "--git-protocol", "https", "--web")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		fmt.Println(ui.Fg(ui.Red, "    sign-in didn't finish: "+err.Error()))
		return false
	}
	_ = exec.Command(gh, "auth", "setup-git").Run()
	fmt.Printf("    %s signed in as %s\n", ui.Fg(ui.Green, "✓"), ghUser())
	return true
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
	if err != nil {
		fmt.Println() // no input: end the question's line
	}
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

// repoExists asks gh, then git, whether the repo is already there. git uses
// the machine's saved GitHub sign-in even when gh is signed in to another
// account or not at all.
func repoExists(repo string) bool {
	if gitSees(repo) {
		return true
	}
	if gh := ghPath(); gh != "" && exec.Command(gh, "repo", "view", repo, "--json", "name").Run() == nil {
		gitUseGh() // gh can see it and git can't: give git gh's sign-in
		return true
	}
	return false
}

// gitSees reports whether git, which does the real cloning and pushing,
// can open the repo with this machine's saved sign-in.
func gitSees(repo string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "ls-remote", "--heads", "https://github.com/"+repo+".git")
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never")
	return cmd.Run() == nil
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

// parsePicks reads "1 3 5", "1,3", "all" or "none" into zero-based indexes.
func parsePicks(answer string, n int) ([]int, error) {
	answer = strings.TrimSpace(strings.Trim(strings.TrimSpace(answer), "[]")) // "[1 2]" copied from the hint
	switch answer {
	case "none", "-", "n", "no":
		return nil, nil
	case "all", "a":
		all := make([]int, n)
		for i := range all {
			all[i] = i
		}
		return all, nil
	}
	seen := map[int]bool{}
	var out []int
	for _, f := range strings.FieldsFunc(answer, func(r rune) bool { return r == ' ' || r == ',' }) {
		var k int
		if _, err := fmt.Sscanf(f, "%d", &k); err != nil || fmt.Sprint(k) != f || k < 1 || k > n {
			return nil, fmt.Errorf("type numbers from 1 to %d, all, or none", n)
		}
		if !seen[k-1] {
			seen[k-1] = true
			out = append(out, k-1)
		}
	}
	return out, nil
}

// guessGitHubUser finds the GitHub user name without asking: from the
// GitHub CLI, git settings, a noreply email, or a repo's remote.
func guessGitHubUser() string {
	if u := ghUser(); u != "" {
		return u
	}
	git := func(args ...string) string {
		out, err := exec.Command("git", args...).Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	}
	if u := git("config", "--global", "github.user"); u != "" {
		return u
	}
	if email := git("config", "--global", "user.email"); strings.HasSuffix(email, "@users.noreply.github.com") {
		u := strings.TrimSuffix(email, "@users.noreply.github.com")
		if i := strings.IndexByte(u, '+'); i >= 0 {
			u = u[i+1:]
		}
		return u
	}
	// not the owner of the repo the user happens to stand in: a clone of
	// someone else's project would suggest their name
	return ""
}

// githubOwner returns the owner in a github.com remote URL.
func githubOwner(url string) string {
	for _, prefix := range []string{"https://github.com/", "git@github.com:", "ssh://git@github.com/"} {
		if rest, ok := strings.CutPrefix(url, prefix); ok {
			owner, _, _ := strings.Cut(rest, "/")
			return owner
		}
	}
	return ""
}

// genericHostname reports names that say nothing about the machine.
func genericHostname(h string) bool {
	h = strings.ToLower(h)
	switch h {
	case "", "localhost", "ubuntu", "debian", "fedora", "linux", "this-machine", "computer", "pc":
		return true
	}
	for _, p := range []string{"desktop-", "laptop-", "win-", "ip-", "macbook", "mac-"} {
		if strings.HasPrefix(h, p) {
			return true
		}
	}
	return false
}

// userName is the login name, cleaned into a board name, or "".
func userName() string {
	for _, k := range []string{"USER", "USERNAME", "LOGNAME"} {
		if v := strings.ToLower(strings.TrimSpace(os.Getenv(k))); v != "" && fleet.CheckName(v) == nil && v != "root" {
			return v
		}
	}
	return ""
}
