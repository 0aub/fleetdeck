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
	"github.com/0aub/fleetdeck/internal/engines"
	"github.com/0aub/fleetdeck/internal/fleet"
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
	out, _ := exec.Command(bin, "--version").Output()
	if err := launch.CheckClaude(cfg); err != nil {
		ok(false, "claude", err.Error())
	} else {
		ok(true, "claude", strings.TrimSpace(string(out))+" "+bin)
	}
	reg, _ := fleet.LoadRegistry()
	checkOptionalEngine := func(eng, label string) {
		need := false
		for _, m := range reg.Sessions {
			if m.EngineName() == eng {
				need = true
				break
			}
		}
		if p, ver, found := engines.Installed(cfg, eng); found {
			detail := p
			if ver != "" {
				detail = ver + " " + p
			}
			ok(true, label, detail)
		} else if need {
			ok(false, label, "not installed (needed by a managed session)")
		} else {
			fmt.Printf("  %s %s %s\n", ui.Dim("·"), ui.Pad(label, 18), ui.Dim("optional · not installed"))
		}
	}
	checkOptionalEngine(engines.EngineAgy, "agy (Antigravity)")
	checkOptionalEngine(engines.EngineCodex, "codex")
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
	if counts["quiet"] > 0 {
		fmt.Println(ui.Dim(fmt.Sprintf("\n    quiet ones (no activity in %d days, not running), newest first:", cfg.RecentDays)))
		shown := 0
		for _, h := range hidden {
			if reasonKind(h.Reason) != "quiet" {
				continue
			}
			where, title := projectFolder(h.Path), ""
			if sess, err := claude.ReadSession(h.Path); err == nil {
				if sess.Cwd != "" {
					where = sess.Cwd
				}
				title = oneLineTitle(sess.Title)
			}
			fmt.Printf("    %s %s %s\n", ui.Dim(h.At.Format("Jan 2 15:04")), ui.Pad(ui.Truncate(title, 34), 34), ui.Dim(ui.Truncate(where, 40)))
			if shown++; shown == 10 {
				break
			}
		}
		fmt.Println(ui.Dim("    show them: fleetdeck config recent-days 7 · a quiet session shows again once it runs"))
	}
	if launch.IsWSL() {
		windowsClaude(since)
	}
	return nil
}

// projectFolder turns Claude Code's folder name back into a readable path.
func projectFolder(transcript string) string {
	return strings.ReplaceAll(filepath.Base(filepath.Dir(transcript)), "-", "/")
}

// windowsClaude reports Claude Code conversations kept on the Windows side,
// which fleetdeck running inside WSL doesn't read.
func windowsClaude(since time.Time) {
	drives, _ := os.ReadDir("/mnt")
	for _, d := range drives {
		if len(d.Name()) != 1 {
			continue
		}
		users, _ := os.ReadDir("/mnt/" + d.Name() + "/Users")
		for _, u := range users {
			dir := "/mnt/" + d.Name() + "/Users/" + u.Name() + "/.claude"
			if _, err := os.Stat(filepath.Join(dir, "projects")); err != nil {
				continue
			}
			found, _ := claude.Discover(dir, since)
			fmt.Printf("\n  %s\n", ui.Bold("Claude Code on Windows"))
			fmt.Printf("    %d recent %s in %s\n", len(found), plural(len(found), "session", "sessions"), dir)
			for i, s := range found {
				if i == 5 {
					break
				}
				fmt.Printf("    %s %s\n", ui.Pad(ui.Truncate(oneLineTitle(s.Title), 44), 44), ui.Dim(s.Cwd))
			}
			if len(found) > 0 {
				fmt.Println(ui.Dim("    fleetdeck inside WSL doesn't show these yet"))
			}
		}
	}
}

func oneLineTitle(s string) string { return strings.Join(strings.Fields(s), " ") }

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
