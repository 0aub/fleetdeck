package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/0aub/fleetdeck/internal/autostart"
	"github.com/0aub/fleetdeck/internal/claude"
	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/daemon"
	"github.com/0aub/fleetdeck/internal/launch"
	"github.com/0aub/fleetdeck/internal/ui"
)

// cmdDoctor checks what fleetdeck depends on and explains sessions that
// don't show up. It changes nothing.
func cmdDoctor(args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ok := func(good bool, what, detail string) {
		mark := ui.Fg(ui.Green, "✓")
		if !good {
			mark = ui.Fg(ui.Red, "✗")
		}
		fmt.Printf("  %s %s %s\n", mark, ui.Pad(what, 18), ui.Dim(detail))
	}
	fmt.Printf("  %s on %s/%s, machine %s\n\n", ui.Bold("fleetdeck "+Version), runtime.GOOS, runtime.GOARCH, cfg.Machine)

	bin := launch.ClaudeBin(cfg)
	out, err := exec.Command(bin, "--version").Output()
	ok(err == nil, "claude", strings.TrimSpace(string(out))+" "+bin)
	gitOut, err := exec.Command("git", "--version").Output()
	ok(err == nil, "git", strings.TrimSpace(string(gitOut)))
	dir := config.ClaudeDir()
	_, err = os.Stat(filepath.Join(dir, "projects"))
	ok(err == nil, "Claude Code data", dir)
	ok(cfg.Hub != "", "hub", orDefault(cfg.Hub, "not set (fleetdeck hub connect OWNER/REPO)"))
	pid, running := daemon.Running()
	ok(running, "daemon", map[bool]string{true: fmt.Sprintf("running (pid %d)", pid), false: "not running (fleetdeck daemon start)"}[running])
	if env, err := autostart.Detect(); err != nil {
		ok(false, "autostart", err.Error())
	} else {
		p := autostart.PlanFor(env)
		ok(true, "autostart", map[bool]string{true: "on · ", false: "off · "}[autostart.IsOn(p)]+p.Path)
	}
	if launch.IsWSL() {
		wt := launch.FindWindowsExe("wt.exe")
		ok(wt != "", "Windows Terminal", orDefault(wt, "not found: sessions open in separate windows"))
	}

	since := time.Now().Add(-time.Duration(cfg.RecentDays) * 24 * time.Hour)
	hidden := claude.Explain(dir, since)
	fmt.Printf("\n  %s\n", ui.Bold("Conversations not on the board"))
	if len(hidden) == 0 {
		fmt.Println(ui.Dim("    none"))
		return nil
	}
	counts := map[string]int{}
	for _, h := range hidden {
		counts[reasonKind(h.Reason)]++
	}
	for _, k := range []string{"quiet", "one-shot", "subagent", "no folder", "unreadable"} {
		if counts[k] > 0 {
			fmt.Printf("    %s %d\n", ui.Pad(k, 12), counts[k])
		}
	}
	fmt.Println(ui.Dim(fmt.Sprintf("\n    newest of them (quiet = no activity in %d days and not running):", cfg.RecentDays)))
	shown := 0
	for _, h := range hidden {
		if reasonKind(h.Reason) == "subagent" {
			continue
		}
		folder := filepath.Base(filepath.Dir(h.Path))
		fmt.Printf("    %s %s\n", ui.Pad(ui.Truncate(folder, 40), 40), ui.Dim(h.Reason))
		if shown++; shown == 10 {
			break
		}
	}
	fmt.Println(ui.Dim("\n    show older ones: fleetdeck config recent-days 7 · a quiet session shows again once it runs"))
	return nil
}

func reasonKind(r string) string {
	switch {
	case strings.HasPrefix(r, "quiet"):
		return "quiet"
	case strings.HasPrefix(r, "one-shot"):
		return "one-shot"
	case r == "subagent":
		return "subagent"
	case strings.HasPrefix(r, "no folder"):
		return "no folder"
	}
	return "unreadable"
}
